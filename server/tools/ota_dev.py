#!/usr/bin/env python3
"""Build/sign locally and publish one signed LuchClock test app over SSH.

No HTTPS/browser upload, no signing key on towerclock. Run from an ESP-IDF
command prompt for build/sign; already signed images only need Python/OpenSSH.
"""
import argparse
import datetime
import hashlib
import os
from pathlib import Path, PurePosixPath
import re
import secrets
import shlex
import shutil
import subprocess
import sys
import tempfile

MAX_IMAGE = 8 * 1024 * 1024
VERSION = re.compile(r"[A-Za-z0-9][A-Za-z0-9._+\-]{0,30}\Z")
HOST = re.compile(r"[A-Za-z0-9_][A-Za-z0-9_.-]*@[A-Za-z0-9][A-Za-z0-9.-]*\Z")


def dev_version():
    return "dev-" + datetime.datetime.now(datetime.timezone.utc).strftime("%Y%m%d%H%M%S") + "-" + secrets.token_hex(3)


def inspect(path):
    if not path.is_file() or path.stat().st_size > MAX_IMAGE:
        raise ValueError("app must be a regular file <= 8 MiB")
    with path.open("rb") as f:
        data = f.read(MAX_IMAGE + 1)
    if len(data) < 208 or len(data) > MAX_IMAGE or data[0] != 0xE9 or data[12:14] != b"\x09\x00" or data[32:36] != b"\x32\x54\xcd\xab":
        raise ValueError("expected ESP32-S3 application image")
    if data[80:112].rstrip(b"\0") != b"luchclock":
        raise ValueError("expected project name luchclock")
    version = data[48:80].rstrip(b"\0").decode("ascii")
    if not VERSION.fullmatch(version):
        raise ValueError("invalid application version")
    signed = len(data) >= 8192 and len(data) % 4096 == 0 and data[-4096:-4094] == b"\xe7\x02"
    return version, signed, hashlib.sha256(data).hexdigest()


def remote_args(args):
    if not HOST.fullmatch(args.host):
        raise ValueError("--host must be user@IPv4-or-DNS-name")
    for p in (args.remote_tool, args.remote_dir, args.remote_espsecure):
        if not PurePosixPath(p).is_absolute() or any(ord(c) < 32 for c in p):
            raise ValueError("remote paths must be absolute Linux paths")
    command = [args.remote_tool, "import", "-stdin", "-channel", "test",
               "-dir", args.remote_dir, "-espsecure", args.remote_espsecure]
    if args.device:
        command += ["-device", args.device]
    # OpenSSH uses a remote shell. Quote every individual argument.
    return ["ssh", "-T", "-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=yes",
            "-o", "ConnectTimeout=10", args.host, shlex.join(command)]


def local_build(args):
    version = args.version or dev_version()
    if not VERSION.fullmatch(version):
        raise ValueError("version must be 1–31 ASCII version characters")
    project = args.project.resolve()
    if not (project / "CMakeLists.txt").is_file():
        raise ValueError("not an ESP-IDF project directory")
    idf_path = os.environ.get("IDF_PATH")
    if not idf_path:
        raise ValueError("activate the ESP-IDF environment first")
    idf = Path(idf_path) / "tools" / "idf.py"
    if not idf.is_file():
        raise ValueError("idf.py not found in IDF_PATH")
    build = project / "build-ota-dev"
    subprocess.run([sys.executable, str(idf), "-B", str(build), "-D",
                    "PROJECT_VER=" + version, "build"], cwd=project, check=True)
    image = build / "luchclock.bin"
    actual, _, _ = inspect(image)
    if actual != version:
        raise ValueError("CMake/ESP-IDF did not honor PROJECT_VER; do not upload")
    return image


def sign(image, key, version):
    if not key.is_file():
        raise ValueError("signing key file not found")
    # Keep the exact signed bytes so a retry doesn't generate a different
    # RSA-PSS signature for the same firmware version.
    output = image.with_name(version + ".ota-signed.bin")
    if output.exists():
        raise ValueError(f"{output} already exists; retry with --image that signed file")
    espsecure = shutil.which("espsecure")
    if not espsecure:
        raise ValueError("espsecure v5 executable not found; activate ESP-IDF")
    with tempfile.TemporaryDirectory(prefix=".ota-sign-", dir=image.parent) as tmp:
        staged = Path(tmp) / "signed.bin"
        subprocess.run([espsecure, "sign-data", "--version", "2", "--keyfile",
                        str(key.resolve()), "--output", str(staged), str(image)], check=True)
        if inspect(staged)[:2] != (version, True):
            raise ValueError("signing did not produce expected app")
        # No overwrite; both files are in the same filesystem.
        os.link(staged, output)
    return output


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    source = parser.add_mutually_exclusive_group(required=True)
    source.add_argument("--image", type=Path, help="already built app image")
    source.add_argument("--project", type=Path, help="ESP-IDF project to build")
    parser.add_argument("--version", help="unique PROJECT_VER for --project (default generated)")
    parser.add_argument("--sign-key", type=Path, help="local RSA-3072 private PEM for unsigned app")
    parser.add_argument("--device", choices=["clock-1", "clock-2", "clock-3", "clock-4"],
                        help="explicitly queue only this controller; omitted = publish only")
    parser.add_argument("--host", default="remchi@192.168.3.86")
    parser.add_argument("--remote-tool", default="/home/remchi/LuchClock/server/build/luchclock-ota")
    parser.add_argument("--remote-dir", default="/home/remchi/.local/share/luchclock/ota")
    parser.add_argument("--remote-espsecure", default="/home/remchi/.local/share/luchclock/ota-tools/bin/espsecure")
    args = parser.parse_args()
    try:
        ssh = remote_args(args)
        if args.image and args.version:
            raise ValueError("--version is only for --project; image metadata is immutable")
        image = local_build(args) if args.project else args.image.resolve()
        version, signed, _ = inspect(image)
        if args.sign_key:
            if signed:
                raise ValueError("app is already signed; omit --sign-key")
            image = sign(image, args.sign_key, version)
        version, signed, sha = inspect(image)
        if not signed:
            raise ValueError("unsigned app; specify --sign-key or build a signed app")
        print(f"Test release {version}\nSHA256 {sha}\nSigned artifact: {image}", flush=True)
        with image.open("rb") as infile:
            subprocess.run(ssh, stdin=infile, check=True, timeout=180)
    except (ValueError, OSError, subprocess.SubprocessError) as exc:
        # Never retry automatically: a job may have been queued despite an SSH
        # disconnect. The operator checks the server before resubmitting.
        print(f"OTA not confirmed: {exc}. Check luchclock-ota list before retrying.", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
