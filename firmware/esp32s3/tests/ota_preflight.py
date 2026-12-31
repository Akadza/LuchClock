"""Exercise the initial USB plan checker with synthetic partitions, no credentials or device."""
import json
from pathlib import Path
import struct
import sys
import tempfile

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "tools"))
from ota_preflight import FEATURES, LAYOUT, PLAN, check  # noqa: E402


with tempfile.TemporaryDirectory() as tmp:
    build = Path(tmp)
    config = build / "sdkconfig"
    config.write_text("CONFIG_LUCH_RUN_PIN=-1\n" + "".join(f"CONFIG_{k}=y\n" for k in FEATURES))
    manifest = build / "flasher_args.json"
    manifest.write_text(json.dumps({"extra_esptool_args": {"chip": "esp32s3"}, "flash_files": PLAN}))
    flags = build / "flash_args"
    flags.write_text("--flash-mode dio --flash-size 16MB --flash-freq 40m\n" +
                     "".join(f"{addr:#x} {name}\n" for addr, name in PLAN.items()))
    for name in PLAN.values():
        (build / name).write_bytes(b"fixture")
    (build / PLAN[0x8000]).write_bytes(b"".join(
        struct.pack("<HBBII16sI", 0x50aa, *entry, label.encode(), 0) for label, entry in LAYOUT.items()))
    (build / PLAN[0xe000]).write_bytes(b"\xff" * 0x2000)
    assert check(build, config) == build / "luchclock.bin"
    for path, replacement in (
        (flags, flags.read_bytes() + b" --erase-all"),
        (config, config.read_bytes() + b"CONFIG_SECURE_BOOT=y\n"),
        (manifest, manifest.read_bytes().replace(b"luchclock.bin", b"firmware.bin")),
        (build / PLAN[0xe000], b"\0" * 0x2000),
        (build / PLAN[0x8000], (build / PLAN[0x8000]).read_bytes().replace(b"ota_0", b"other")),
    ):
        original = path.read_bytes()
        path.write_bytes(replacement)
        try:
            check(build, config)
        except ValueError:
            pass
        else:
            raise AssertionError(f"Accepted invalid {path.name}")
        path.write_bytes(original)
print("PASS initial OTA layout and USB write set")
