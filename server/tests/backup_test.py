import contextlib
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import sqlite3
import tempfile
from types import SimpleNamespace
import unittest
from unittest.mock import patch

SERVER = Path(__file__).parents[1]
spec = importlib.util.spec_from_file_location("backup", SERVER / "tools/backup.py")
backup = importlib.util.module_from_spec(spec)
spec.loader.exec_module(backup)


class BackupTest(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.base = Path(self.temp.name)
        self.root = self.base / "backups"
        self.data = self.base / "data"
        self.data.mkdir()
        self.runtime = self.data / "device-access/runtime"
        self.runtime.mkdir(parents=True)
        for name in backup.RUNTIME_FILES:
            (self.runtime / name).write_bytes(name.encode())
        self.offline = self.runtime.parent / "offline"
        self.offline.mkdir()
        (self.offline / "ca.key").write_bytes(b"SECRET NOT FOR BACKUP")
        (self.runtime.parent / "enrollment").mkdir()
        (self.runtime.parent / "enrollment/clock-1.json").write_bytes(b"secret enrollment")
        (self.data / "admins.json").write_bytes(b'{"admins":[]}')
        self.server = self.base / "server"
        (self.server / "build").mkdir(parents=True)
        (self.server / "build/luchclock").write_bytes(b"server binary")
        (self.server / "build/luchclock-ota").write_bytes(b"ota binary")
        (self.server / "brand").mkdir()
        (self.server / "brand/logo.png").write_bytes(b"logo")
        self.journal = self.data / "journals.sqlite3"
        self.jdb = sqlite3.connect(self.journal)
        self.addCleanup(self.jdb.close)
        self.jdb.executescript((SERVER / "internal/journal/schema.sql").read_text())
        self.jdb.executescript((SERVER / "internal/journal/receipts.sql").read_text())
        self.jdb.execute("INSERT INTO journals(name,capacity) VALUES('server',123)")
        self.jdb.commit()
        self.ota = self.data / "ota"
        self.ota.mkdir()
        (self.ota / "signing-public.pem").write_bytes(b"public key")
        self.odb = sqlite3.connect(self.ota / "state.sqlite3")
        self.addCleanup(self.odb.close)
        self.odb.executescript("""
        PRAGMA journal_mode=WAL;
        PRAGMA wal_autocheckpoint=0;
        PRAGMA application_id=1280267329;
        PRAGMA user_version=2;
        CREATE TABLE release(sha TEXT PRIMARY KEY, version TEXT UNIQUE NOT NULL, payload BLOB NOT NULL,
          channel TEXT NOT NULL DEFAULT 'stable', available INTEGER NOT NULL DEFAULT 1, added_order INTEGER NOT NULL DEFAULT 0);
        CREATE TABLE job(id TEXT PRIMARY KEY, device TEXT NOT NULL, active INTEGER NOT NULL, payload BLOB NOT NULL);
        CREATE TABLE device_image(device TEXT PRIMARY KEY, confirmed_elf TEXT, previous_elf TEXT, observed_elf TEXT);
        """)
        self.r1 = self.add_image(b"firmware-1", "v1")
        self.r2 = self.add_image(b"firmware-2", "v2")
        self.odb.execute("INSERT INTO job VALUES(?,?,?,?)", ("j", "clock-1", 1, json.dumps({"release": self.r1})))
        self.odb.commit()
        # This is deliberately not checkpointed to the main database.
        self.assertTrue((self.ota / "state.sqlite3-wal").stat().st_size > 0)
        self.config = self.base / "lan.conf"
        self.config.write_text(f"""LUCHCLOCK_LAN=192.168.3.86:80
LUCHCLOCK_LAN_CIDR=192.168.3.0/24
LUCHCLOCK_ADMINS={self.data}/admins.json
LUCHCLOCK_DEVICE_LISTEN=192.168.3.86:8443
LUCHCLOCK_DEVICE_CIDR=192.168.3.0/24
LUCHCLOCK_DEVICE_DIR={self.runtime}
LUCHCLOCK_OTA_DIR={self.ota}
""")
        self.unit = self.base / "luchclock@.service"
        self.unit.write_text("[Service]\nUser=%i\n")
        self.args = SimpleNamespace(keep=2, server=self.server, journal=self.journal,
                                    config=self.config, unit=self.unit)
        env = patch.dict(os.environ, {}, clear=True)
        env.start()
        self.addCleanup(env.stop)

    def add_image(self, data, version):
        sha = hashlib.sha256(data).hexdigest()
        r = {"sha256": sha, "size_bytes": len(data), "firmware_version": version}
        (self.ota / (sha + ".bin")).write_bytes(data)
        self.odb.execute("INSERT INTO release(sha,version,payload) VALUES(?,?,?)",
                         (sha, version, json.dumps(r)))
        return r

    def snapshot(self):
        return Path(backup.create(self.args, self.root)["snapshot"])

    def test_live_wal_and_journal_restore(self):
        path = self.snapshot()
        manifest = backup.verify(path)
        self.assertEqual(len([n for n in manifest["files"] if n.endswith(".bin")]), 2)
        self.assertFalse(any("enrollment" in n or "offline" in n or n.endswith("ca.key")
                             for n in manifest["files"]))
        self.assertIn("device-runtime/server.pem", manifest["files"])
        self.assertFalse((path / "ota/state.sqlite3-wal").exists())
        self.assertEqual((self.ota / "state.sqlite3-wal").exists(), True)
        with contextlib.closing(sqlite3.connect(path / "ota/state.sqlite3")) as copied:
            self.assertEqual(copied.execute("SELECT count(*) FROM job WHERE active=1").fetchone()[0], 1)
        with contextlib.closing(sqlite3.connect(path / "data/journals.sqlite3")) as copied:
            self.assertEqual(copied.execute("SELECT capacity FROM journals").fetchone()[0], 123)
        target = self.base / "restore"
        backup.restore_check(path, target)
        self.assertEqual(backup.verify(target), manifest)
        with self.assertRaises(FileExistsError):
            backup.restore_check(path, target)
        self.assertEqual(backup.status(self.root, 36)["snapshot"], str(path))

    def test_images_pinned_without_holding_writer_during_copy(self):
        original = backup.copy_open
        removed = False

        def copy_with_rotation(source, dest, expected=None):
            nonlocal removed
            if expected == self.r2["sha256"] and not removed:
                # The metadata snapshot lock MUST be released by now.
                self.odb.execute("BEGIN IMMEDIATE")
                self.odb.execute("UPDATE release SET available=0 WHERE sha=?", (expected,))
                self.odb.commit()
                (self.ota / (expected + ".bin")).unlink()
                removed = True
            return original(source, dest, expected)

        with patch.object(backup, "copy_open", side_effect=copy_with_rotation):
            path = self.snapshot()
        self.assertTrue(removed)
        self.assertFalse((self.ota / (self.r2["sha256"] + ".bin")).exists())
        self.assertIn("ota/" + self.r2["sha256"] + ".bin", backup.verify(path)["files"])

    def test_rotation_only_after_verified_backup_and_corruption(self):
        first = self.snapshot()
        second = self.snapshot()
        unknown = self.root / "manual"
        unknown.mkdir()
        # Missing available image means the new stage is never published.
        image = self.ota / (self.r1["sha256"] + ".bin")
        data = image.read_bytes()
        image.unlink()
        with self.assertRaises(OSError):
            self.snapshot()
        self.assertTrue(first.exists() and second.exists())
        self.assertEqual(len(backup.snapshots(self.root)), 2)
        image.write_bytes(data)
        third = self.snapshot()
        self.assertFalse(first.exists())
        self.assertTrue(second.exists() and third.exists() and unknown.exists())
        (third / "data/admins.json").write_bytes(b"corrupted")
        with self.assertRaisesRegex(ValueError, "SHA-256"):
            backup.verify(third)
        dest = self.base / "never-created"
        with self.assertRaises(ValueError):
            backup.restore_check(third, dest)
        self.assertFalse(dest.exists())

    def test_no_ota_and_missing_configured_db(self):
        self.config.write_text("\n".join(self.config.read_text().splitlines()[:3]) + "\n")
        p = self.snapshot()
        names = backup.verify(p)["files"]
        self.assertFalse(any(n.startswith(("ota/", "device-runtime/")) for n in names))
        self.config.write_text(self.config.read_text() +
                               f"LUCHCLOCK_DEVICE_LISTEN=192.168.3.86:8443\nLUCHCLOCK_DEVICE_CIDR=192.168.3.0/24\nLUCHCLOCK_DEVICE_DIR={self.runtime}\nLUCHCLOCK_OTA_DIR={self.base}/absent\n")
        with self.assertRaises(OSError):
            self.snapshot()
        self.assertTrue(p.exists())

    def test_busy_or_low_space_does_not_replace_backup(self):
        first = self.snapshot()
        self.odb.execute("BEGIN IMMEDIATE")
        try:
            with self.assertRaises(sqlite3.OperationalError):
                self.snapshot()
        finally:
            self.odb.rollback()
        with patch.object(backup.shutil, "disk_usage", return_value=SimpleNamespace(free=0)):
            with self.assertRaisesRegex(ValueError, "space"):
                self.snapshot()
        self.assertEqual(backup.snapshots(self.root), [first])

    def test_reject_unsafe_paths(self):
        # A symlink to secrets must not be copied as an allowed brand file.
        (self.server / "brand/logo.png").unlink()
        (self.server / "brand/logo.png").symlink_to(self.offline / "ca.key")
        with self.assertRaises(OSError):
            self.snapshot()
        self.assertEqual(backup.snapshots(self.root), [])


if __name__ == "__main__":
    unittest.main()
