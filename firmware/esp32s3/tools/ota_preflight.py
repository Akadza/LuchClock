"""Check an initial LuchClock USB flash plan offline. This script never opens a serial port."""
import argparse
import json
from pathlib import Path
import shlex
import struct
import subprocess

# The old slot and both private NVS partitions must stay outside the USB write set.
LAYOUT = {
    "nvs":     (1, 0x02, 0x009000, 0x005000),
    "otadata": (1, 0x00, 0x00e000, 0x002000),
    "ota_0":   (0, 0x10, 0x010000, 0x600000),
    "ota_1":   (0, 0x11, 0x610000, 0x600000),
    "luchcfg": (1, 0x02, 0xc10000, 0x020000),
    "luchkeys": (1, 0x02, 0xc30000, 0x010000),
}
PLAN = {0: "bootloader.bin", 0x8000: "partition-table.bin",
        0xe000: "ota_data_initial.bin", 0x10000: "luchclock.bin"}
FEATURES = ("LUCH_AS5600", "ESPTOOLPY_FLASHSIZE_16MB", "BOOTLOADER_APP_ROLLBACK_ENABLE",
            "SECURE_SIGNED_APPS_NO_SECURE_BOOT", "SECURE_SIGNED_APPS_RSA_SCHEME",
            "SECURE_SIGNED_ON_UPDATE_NO_SECURE_BOOT", "SECURE_BOOT_BUILD_SIGNED_BINARIES")
FORBIDDEN = ("SECURE_BOOT", "BOOTLOADER_APP_ANTI_ROLLBACK", "SECURE_FLASH_ENC_ENABLED")


def check(build, config):
    lines = set(config.read_text(encoding="utf-8").splitlines())
    if (any(f"CONFIG_{k}=y" not in lines for k in FEATURES) or
            any(f"CONFIG_{k}=y" in lines for k in FORBIDDEN) or "CONFIG_LUCH_RUN_PIN=-1" not in lines):
        raise ValueError("Require signed AS5600, rollback, output disabled and no hardware security changes")
    args = json.loads((build / "flasher_args.json").read_text(encoding="utf-8"))
    files = {int(k, 0): (build / v).resolve() for k, v in args["flash_files"].items()}
    if (args["extra_esptool_args"]["chip"] != "esp32s3" or len(args["flash_files"]) != len(PLAN)
            or {k: v.name for k, v in files.items()} != PLAN):
        raise ValueError("Unexpected USB write set or chip")
    # Check the literal argument file consumed by esptool as well as IDF's JSON plan.
    options = shlex.split((build / "flash_args").read_text(encoding="utf-8"))
    settings = dict(zip(options[:6:2], options[1:6:2]))
    if (len(options) != 6 + 2 * len(PLAN) or settings.get("--flash-mode") != "dio"
            or settings.get("--flash-freq") != "40m"
            or settings.get("--flash-size") not in {"16MB", "detect", "keep"}
            or {int(k, 0): (build / v).resolve() for k, v in zip(options[6::2], options[7::2])} != files):
        raise ValueError("Unexpected esptool options or mismatch with flasher_args.json")
    for addr, limit in zip(PLAN, (0x8000, 0x1000, 0x2000, LAYOUT["ota_0"][3])):
        path = files[addr]
        if not path.is_relative_to(build.resolve()) or not 0 < path.stat().st_size <= limit:
            raise ValueError(f"Image outside build or slot at {addr:#x}")
    if files[0xe000].read_bytes() != b"\xff" * 0x2000:
        raise ValueError("Unexpected initial otadata")
    table = {}
    for entry in struct.iter_unpack("<HBBII16sI", files[0x8000].read_bytes()):
        magic, kind, subtype, offset, size, raw, flags = entry
        if magic != 0x50AA:
            break
        label = raw.rstrip(b"\0").decode("ascii")
        if flags or label in table:
            raise ValueError("Unsupported partition flags or duplicate label")
        table[label] = (kind, subtype, offset, size)
    if table != LAYOUT:
        raise ValueError("Unexpected partition layout")
    return files[0x10000]


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("build", type=Path)
    parser.add_argument("public_key", type=Path)
    parser.add_argument("--sdkconfig", type=Path)
    args = parser.parse_args()
    try:
        app = check(args.build, args.sdkconfig or args.build / "sdkconfig")
        subprocess.run(["espsecure", "verify-signature", "--version", "2",
                        "--keyfile", args.public_key, app], check=True)
    except (ValueError, KeyError, OSError, struct.error, subprocess.CalledProcessError) as error:
        parser.error(str(error))
    print("PASS signed initial USB plan. No device touched. Full flash resets otadata.")


if __name__ == "__main__":
    main()
