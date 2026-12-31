#!/usr/bin/env python3
"""Private, online LuchClock snapshots and isolated restore checks (Linux)."""
import argparse
import contextlib
import datetime as dt
import fcntl
import hashlib
import json
import os
from pathlib import Path
import re
import secrets
import shlex
import shutil
import sqlite3
import stat
import sys
import tempfile
import time

FORMAT = 1
JOURNAL_APP = 1280657996
OTA_APP = 1280267329
MAX_IMAGE = 8 * 1024 * 1024
MAX_RELEASES = 32
MIN_FREE = 512 * 1024 * 1024
CHUNK = 1024 * 1024
SNAPSHOT = re.compile(r"backup-\d{8}T\d{6}\.\d{6}Z-[a-f0-9]{8}\Z")
SHA = re.compile(r"[a-f0-9]{64}\Z")
RUNTIME_KEYS = ("LUCHCLOCK_LAN", "LUCHCLOCK_LAN_CIDR", "LUCHCLOCK_ADMINS",
                "LUCHCLOCK_DEVICE_LISTEN", "LUCHCLOCK_DEVICE_CIDR",
                "LUCHCLOCK_DEVICE_DIR", "LUCHCLOCK_OTA_DIR")
BINARIES = ("luchclock", "luchclock-admin", "luchclock-provision", "luchclock-ota", "simulator")
RUNTIME_FILES = ("devices.json", "server.pem", "ca.crt")
BRAND = ("logo.webp", "logo.png", "background.jpg")
FIXED = {"config/lan.conf", "config/luchclock@.service", "data/journals.sqlite3",
         "data/admins.json", "ota/state.sqlite3", "ota/signing-public.pem"}
FIXED.update("bin/" + f for f in BINARIES)
FIXED.update("device-runtime/" + f for f in RUNTIME_FILES)
FIXED.update("brand/" + f for f in BRAND)


def require(condition, message):
    if not condition:
        raise ValueError(message)


def allowed(name):
    return name in FIXED or bool(re.fullmatch(r"ota/[a-f0-9]{64}\.bin", name))


def utcnow():
    return dt.datetime.now(dt.timezone.utc)


def sync_dir(path):
    fd = os.open(path, os.O_RDONLY | os.O_DIRECTORY)
    try:
        os.fsync(fd)
    finally:
        os.close(fd)


def sync_tree(path):
    for directory, _, _ in os.walk(path, topdown=False):
        sync_dir(directory)


def private_dir(path, create=False):
    if create:
        path.mkdir(mode=0o700, parents=True, exist_ok=True)
    st = path.lstat()
    require(stat.S_ISDIR(st.st_mode) and not st.st_mode & 0o077 and st.st_uid == os.getuid(),
            f"expected private owned directory (0700): {path}")
    return path


def ensure_space(path, size):
    require(shutil.disk_usage(path).free >= size + MIN_FREE,
            "not enough backup space; keep at least 512 MiB free")


def regular(path):
    fd = os.open(path, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK)
    try:
        st = os.fstat(fd)
        require(stat.S_ISREG(st.st_mode), f"not a regular file: {path}")
        return os.fdopen(fd, "rb")
    except BaseException:
        os.close(fd)
        raise


def identity(st):
    return st.st_dev, st.st_ino, st.st_size, st.st_mtime_ns


def copy_open(source, dest, expected=None):
    before = os.fstat(source.fileno())
    require(stat.S_ISREG(before.st_mode), "non-regular backup source")
    dest.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
    ensure_space(dest.parent, before.st_size)
    h = hashlib.sha256()
    remaining = before.st_size
    with dest.open("xb") as out:
        os.fchmod(out.fileno(), 0o600)
        while remaining:
            b = source.read(min(CHUNK, remaining))
            require(bool(b), "backup source shortened")
            out.write(b)
            h.update(b)
            remaining -= len(b)
        require(not source.read(1), "backup source grew")
        require(identity(before) == identity(os.fstat(source.fileno())), "backup source modified")
        out.flush()
        os.fsync(out.fileno())
    if expected is not None:
        require(h.hexdigest() == expected, "OTA image SHA-256 mismatch")


def copy_file(source, dest):
    with regular(source) as f:
        before = identity(os.fstat(f.fileno()))
        copy_open(f, dest)
    return before


def digest(path):
    with regular(path) as f:
        h = hashlib.sha256()
        size = 0
        while True:
            b = f.read(CHUNK)
            if not b:
                break
            h.update(b)
            size += len(b)
        return {"sha256": h.hexdigest(), "bytes": size}


def connection(path, mode="ro", immutable=False, timeout=1.0):
    # NEVER use immutable on a live DB: it ignores the WAL.
    require(stat.S_ISREG(path.lstat().st_mode), f"not a regular SQLite file: {path}")
    uri = path.absolute().as_uri() + "?mode=" + mode + ("&immutable=1" if immutable else "")
    return sqlite3.connect(uri, uri=True, timeout=timeout, isolation_level=None)


def deadline_callback(deadline):
    def progress(_status, _remaining, _total):
        if time.monotonic() > deadline:
            raise TimeoutError("SQLite backup deadline exceeded")
    return progress


def sqlite_snapshot(source, dest, timeout=10.0):
    dest.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
    deadline = time.monotonic() + timeout
    with contextlib.closing(connection(source, timeout=min(timeout, .5))) as src:
        pages = src.execute("PRAGMA page_count").fetchone()[0]
        size = src.execute("PRAGMA page_size").fetchone()[0]
        # Both DB and any temporary rollback/WAL pages must fit.
        ensure_space(dest.parent, 2 * pages * size)
        with contextlib.closing(sqlite3.connect(dest, isolation_level=None)) as dst:
            os.chmod(dest, 0o600)
            src.backup(dst, pages=64, progress=deadline_callback(deadline), sleep=.05)
            # Make the COPY standalone; never change the live journal mode.
            mode = dst.execute("PRAGMA journal_mode=DELETE").fetchone()[0]
            require(mode.lower() == "delete", "could not detach snapshot from WAL")
    with regular(dest) as f:
        os.fsync(f.fileno())
    require(not any(Path(str(dest) + suffix).exists() for suffix in ("-wal", "-shm", "-journal")),
            "snapshot still has SQLite sidecars")


def check_db(path, app, version):
    with contextlib.closing(connection(path, immutable=True)) as db:
        require(db.execute("PRAGMA application_id").fetchone()[0] == app, "wrong SQLite application ID")
        require(db.execute("PRAGMA user_version").fetchone()[0] == version, "unsupported SQLite schema")
        require(db.execute("PRAGMA integrity_check").fetchall() == [("ok",)], "SQLite integrity check failed")
        require(not db.execute("PRAGMA foreign_key_check").fetchone(), "SQLite foreign key check failed")


def ota_inventory(db):
    result = {}
    for sha, payload in db.execute("SELECT sha,payload FROM release WHERE available=1"):
        data = json.loads(payload)
        require(isinstance(sha, str) and SHA.fullmatch(sha) and data["sha256"] == sha, "invalid image identity")
        size = data["size_bytes"]
        require(type(size) is int and 0 < size <= MAX_IMAGE, "invalid OTA image size")
        result[sha] = size
    require(len(result) <= MAX_RELEASES, "OTA image count exceeds supported cap")
    active = db.execute("SELECT payload FROM job WHERE active=1").fetchall()
    require(len(active) <= 1, "more than one active OTA job")
    for (payload,) in active:
        r = json.loads(payload)["release"]
        require(result.get(r["sha256"]) == r["size_bytes"], "active job has no available image")
    return result


def ota_snapshot(directory, stage):
    # Match the OTA writer's SQLite transaction discipline, but only hold the
    # lock while copying metadata and opening at most 32 immutable inodes.
    # An unlink by rotation after COMMIT cannot invalidate an open Linux fd.
    dbpath = directory / "state.sqlite3"
    with contextlib.ExitStack() as files:
        with contextlib.closing(connection(dbpath, "rw", timeout=1.0)) as guard:
            guard.execute("BEGIN IMMEDIATE")
            try:
                require(guard.execute("PRAGMA application_id").fetchone()[0] == OTA_APP and
                        guard.execute("PRAGMA user_version").fetchone()[0] == 2, "expected OTA schema v2")
                start = time.monotonic()
                images = ota_inventory(guard)
                total = sum(images.values())
                ensure_space(stage, total)
                sqlite_snapshot(dbpath, stage / "ota/state.sqlite3", timeout=1.8)
                handles = {}
                for sha, size in images.items():
                    f = files.enter_context(regular(directory / (sha + ".bin")))
                    require(os.fstat(f.fileno()).st_size == size, "OTA image missing or wrong size")
                    handles[sha] = f
                require(time.monotonic() - start < 2.5, "OTA snapshot lock budget exceeded")
            finally:
                guard.rollback()
        # Copying/hashing the 256 MiB budget happens AFTER releasing the lock.
        for sha, f in handles.items():
            copy_open(f, stage / "ota" / (sha + ".bin"), sha)


def config_values(path):
    # Supported LuchClock deployment format: one KEY=VALUE per line,
    # optional single/double quoting; no interpolation or shell execution.
    values = {}
    with regular(path) as f:
        raw = f.read(64 * 1024 + 1)
    require(len(raw) <= 64 * 1024, "LAN configuration too large")
    for line in raw.decode("utf-8").splitlines():
        line = line.strip()
        if not line or line.startswith(("#", ";")):
            continue
        key, sep, value = line.partition("=")
        key = key.strip()
        if key not in RUNTIME_KEYS:
            continue
        require(sep and key not in values and "\\" not in value, "unsupported or duplicate LAN setting: " + key)
        parts = shlex.split(value, comments=False, posix=True)
        require(len(parts) <= 1, "quote a value containing whitespace: " + key)
        values[key] = parts[0] if parts else ""
    return values


def required_from_config(values):
    require(all(values.get(k) for k in RUNTIME_KEYS[:3]), "LAN address, CIDR and administrator file required")
    device = [bool(values.get(k)) for k in RUNTIME_KEYS[3:6]]
    require(not any(device) or all(device), "incomplete device ingress configuration")
    require(not values.get("LUCHCLOCK_OTA_DIR") or all(device), "OTA requires device runtime")
    return all(device), bool(values.get("LUCHCLOCK_OTA_DIR"))


def entries(path):
    result = {}
    for directory, dirs, files in os.walk(path, followlinks=False):
        d = Path(directory)
        for name in dirs:
            require(stat.S_ISDIR((d / name).lstat().st_mode), "unexpected directory entry")
        for name in files:
            p = d / name
            rel = p.relative_to(path).as_posix()
            require(rel == "manifest.json" or allowed(rel), "unexpected backup file: " + rel)
            require(stat.S_ISREG(p.lstat().st_mode), "unexpected backup file type")
            if rel != "manifest.json":
                result[rel] = digest(p)
    return result


def verify(path):
    private_dir(path)
    with regular(path / "manifest.json") as f:
        manifest = json.load(f)
    require(manifest["format"] == FORMAT, "unsupported backup format")
    require(isinstance(manifest["files"], dict), "invalid manifest")
    created = dt.datetime.fromisoformat(manifest["created_at"])
    require(created.tzinfo is not None, "invalid backup timestamp")
    actual = entries(path)
    require(actual == manifest["files"], "backup files/size/SHA-256 do not match manifest")
    required = {"config/lan.conf", "config/luchclock@.service", "data/journals.sqlite3",
                "data/admins.json", "bin/luchclock"}
    device, ota = required_from_config(config_values(path / "config/lan.conf"))
    if device:
        required.update("device-runtime/" + f for f in RUNTIME_FILES)
    require(device == any(name.startswith("device-runtime/") for name in actual), "device backup configuration mismatch")
    if ota:
        required.update(("ota/state.sqlite3", "bin/luchclock-ota"))
    require(ota == any(name.startswith("ota/") for name in actual), "OTA backup configuration mismatch")
    require(required <= actual.keys(), "required backup files missing")
    check_db(path / "data/journals.sqlite3", JOURNAL_APP, 2)
    if ota:
        dbpath = path / "ota/state.sqlite3"
        check_db(dbpath, OTA_APP, 2)
        with contextlib.closing(connection(dbpath, immutable=True)) as db:
            images = ota_inventory(db)
        actual_images = {name for name in actual if name.startswith("ota/") and name.endswith(".bin")}
        require(actual_images == {"ota/" + sha + ".bin" for sha in images}, "OTA archive inventory mismatch")
        if images:
            require("ota/signing-public.pem" in actual, "OTA public signing key missing")
        for sha, size in images.items():
            require(actual["ota/" + sha + ".bin"] == {"sha256": sha, "bytes": size},
                    "OTA archived image SHA-256/size mismatch")
    return manifest


def root_lock(root):
    # Dedicated directory, no lock file supplied from untrusted input.
    fd = os.open(root / ".lock", os.O_CREAT | os.O_RDWR | os.O_NOFOLLOW | os.O_NONBLOCK, 0o600)
    try:
        require(stat.S_ISREG(os.fstat(fd).st_mode), "invalid backup lock")
        fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
        return os.fdopen(fd, "rb")
    except BaseException:
        os.close(fd)
        raise


def snapshots(root):
    return sorted((p for p in root.iterdir()
                   if SNAPSHOT.fullmatch(p.name) and stat.S_ISDIR(p.lstat().st_mode)
                   and (p / "manifest.json").is_file()), key=lambda p: p.name, reverse=True)


def rotate(root, keep, current):
    # Only complete directories generated by this tool. Never remove the
    # newly verified backup, including after a backward clock adjustment.
    others = [p for p in snapshots(root) if p != current]
    for old in others[keep - 1:]:
        shutil.rmtree(old)
    sync_dir(root)


def create(args, root):
    require(1 <= args.keep <= 30, "keep must be 1..30")
    require(sqlite3.sqlite_version_info >= (3, 37, 0), "Python SQLite >=3.37 required")
    private_dir(root, create=True)
    with root_lock(root):
        values = config_values(args.config)
        # systemd already parsed EnvironmentFile. Refuse disagreements with
        # its loaded values rather than omit configured credentials.
        for key in RUNTIME_KEYS:
            if key in os.environ:
                require(os.environ[key] == values.get(key, ""), "configuration changed or unsupported syntax: " + key)
        device, ota = required_from_config(values)
        configured = [Path(values[k]) for k in ("LUCHCLOCK_ADMINS", "LUCHCLOCK_DEVICE_DIR", "LUCHCLOCK_OTA_DIR") if values.get(k)]
        require(all(p.is_absolute() for p in configured), "runtime paths must be absolute")
        resolved = root.resolve()
        for source in [args.server, args.journal.parent] + [p for p in configured if p.is_dir()]:
            require(resolved != source.resolve() and source.resolve() not in resolved.parents,
                    "backup root cannot be inside runtime storage")
        # A SIGKILL can leave a private stage; only remove stages created by
        # this tool on a subsequent exclusive run.
        for p in root.glob(".incomplete-*"):
            if re.fullmatch(r"\.incomplete-[a-z0-9_]{8}", p.name) and stat.S_ISDIR(p.lstat().st_mode):
                shutil.rmtree(p)
        ensure_space(root, 0)
        stage = Path(tempfile.mkdtemp(prefix=".incomplete-", dir=root))
        seen = {}
        def take(src, name, optional=False):
            if optional and not src.exists() and not src.is_symlink():
                return
            seen[src] = copy_file(src, stage / name)
        try:
            take(args.config, "config/lan.conf")
            require(config_values(stage / "config/lan.conf") == values, "configuration changed during backup")
            take(args.unit, "config/luchclock@.service")
            take(Path(values["LUCHCLOCK_ADMINS"]), "data/admins.json")
            for name in BINARIES:
                take(args.server / "build" / name, "bin/" + name,
                     optional=name != "luchclock" and not (ota and name == "luchclock-ota"))
            for name in BRAND:
                take(args.server / "brand" / name, "brand/" + name, optional=True)
            sqlite_snapshot(args.journal, stage / "data/journals.sqlite3")
            if device:
                for name in RUNTIME_FILES:
                    take(Path(values["LUCHCLOCK_DEVICE_DIR"]) / name, "device-runtime/" + name)
            if ota:
                directory = Path(values["LUCHCLOCK_OTA_DIR"])
                take(directory / "signing-public.pem", "ota/signing-public.pem", optional=True)
                ota_snapshot(directory, stage)
            for path, before in seen.items():
                with regular(path) as f:
                    require(identity(os.fstat(f.fileno())) == before, "configuration or binary changed during backup")
            created = utcnow()
            manifest = {"format": FORMAT, "created_at": created.isoformat(), "files": entries(stage)}
            with (stage / "manifest.json").open("x", encoding="utf-8") as f:
                os.fchmod(f.fileno(), 0o600)
                json.dump(manifest, f, indent=2, sort_keys=True)
                f.write("\n")
                f.flush()
                os.fsync(f.fileno())
            verify(stage)
            sync_tree(stage)
            target = root / ("backup-" + created.strftime("%Y%m%dT%H%M%S.%fZ") + "-" + secrets.token_hex(4))
            stage.rename(target)
            sync_dir(root)
            rotate(root, args.keep, target)
            return {"snapshot": str(target), "files": len(manifest["files"]),
                    "bytes": sum(f["bytes"] for f in manifest["files"].values())}
        finally:
            if stage.exists():
                shutil.rmtree(stage)


def restore_check(source, target):
    manifest = verify(source)
    target.mkdir(mode=0o700)  # fail if it exists; never overwrite anything
    try:
        for name in sorted(manifest["files"]):
            copy_file(source / name, target / name)
        copy_file(source / "manifest.json", target / "manifest.json")
        verify(target)
        sync_tree(target)
        sync_dir(target.parent)
    except BaseException:
        shutil.rmtree(target)
        raise
    return {"verified_restore": str(target), "files": len(manifest["files"])}


def newest(root):
    private_dir(root)
    found = snapshots(root)
    require(bool(found), "no completed backup")
    return found[0]


def status(root, max_age_hours):
    path = newest(root)
    # This is freshness, not a full integrity scan. verify does that.
    with regular(path / "manifest.json") as f:
        data = json.load(f)
    require(data["format"] == FORMAT, "unsupported backup format")
    age = (utcnow() - dt.datetime.fromisoformat(data["created_at"])).total_seconds()
    require(0 <= age <= max_age_hours * 3600, "last completed backup is stale or clock is incorrect")
    return {"snapshot": str(path), "last_success_at": data["created_at"],
            "age_seconds": round(age), "snapshots": len(snapshots(root))}


def main():
    os.umask(0o077)
    parser = argparse.ArgumentParser(description=__doc__)
    home = Path.home()
    parser.add_argument("--root", type=Path, default=Path(os.environ.get("LUCHCLOCK_BACKUP_DIR", home / ".local/share/luchclock-backups")))
    commands = parser.add_subparsers(dest="command", required=True)
    c = commands.add_parser("create")
    c.add_argument("--server", type=Path, default=home / "LuchClock/server")
    c.add_argument("--journal", type=Path, default=home / ".local/share/luchclock/journals.sqlite3")
    c.add_argument("--config", type=Path, default=Path("/etc/luchclock/lan.conf"))
    c.add_argument("--unit", type=Path, default=Path("/etc/systemd/system/luchclock@.service"))
    c.add_argument("--keep", type=int, default=os.environ.get("LUCHCLOCK_BACKUP_KEEP", "7"))
    v = commands.add_parser("verify")
    v.add_argument("snapshot", type=Path, nargs="?")
    r = commands.add_parser("restore-check")
    r.add_argument("snapshot", type=Path)
    r.add_argument("target", type=Path)
    s = commands.add_parser("status")
    s.add_argument("--max-age-hours", type=int, default=36)
    args = parser.parse_args()
    try:
        require(args.root.is_absolute(), "backup root must be absolute")
        if args.command == "create":
            result = create(args, args.root)
        elif args.command == "verify":
            path = args.snapshot or newest(args.root)
            result = {"verified": str(path), "files": len(verify(path)["files"])}
        elif args.command == "restore-check":
            result = restore_check(args.snapshot, args.target)
        else:
            require(1 <= args.max_age_hours <= 720, "invalid freshness threshold")
            result = status(args.root, args.max_age_hours)
        print(json.dumps(result, indent=2))
    except (OSError, sqlite3.Error, ValueError, KeyError, TypeError) as exc:
        print("LuchClock backup failed: " + str(exc), file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
