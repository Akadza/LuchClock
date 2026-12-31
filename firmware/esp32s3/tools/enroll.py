"""Build only the private luchkeys partition with Espressif's official generator."""
import argparse
import getpass
import ipaddress
import json
import os
from pathlib import Path
import re
import ssl
import subprocess
import sys
import tempfile
import warnings

SIZE = 0x10000
NETWORKS = [ipaddress.ip_network(x) for x in ("10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16")]


def entries(ssid, password, record=None):
    if not 1 <= len(ssid.encode()) <= 32 or not (8 <= len(password.encode()) <= 63
                                                or re.fullmatch("[0-9a-fA-F]{64}", password)):
        raise ValueError("Invalid Wi-Fi settings")
    result = {"network": {"ssid": ssid, "password": password}}
    if record is not None:
        if record["version"] != 1 or not re.fullmatch("clock-[1-4]", record["device_id"]):
            raise ValueError("Invalid controller ID/version")
        host, port = record["address"].rsplit(":", 1)
        if port != "8443" or not any(ipaddress.IPv4Address(host) in network for network in NETWORKS):
            raise ValueError("Invalid controller listener")
        if not re.fullmatch("[a-f0-9]{64}", record["token"]):
            raise ValueError("Invalid enrollment")
        pem = record["ca_pem"]
        if not pem.startswith("-----BEGIN CERTIFICATE-----") or len(pem.encode()) >= 2048:
            raise ValueError("Invalid CA")
        context = ssl.SSLContext(ssl.PROTOCOL_TLS_CLIENT)
        context.load_verify_locations(cadata=pem)
        result["controller"] = {key: record[key] for key in ("device_id", "address", "token", "ca_pem")}
    if any("\x00" in v for group in result.values() for v in group.values()):
        raise ValueError("Embedded NUL")
    return result


def generate(data, output):
    generator = Path(os.environ["IDF_PATH"]) / "components/nvs_flash/nvs_partition_generator/nvs_partition_gen.py"
    if not generator.is_file():
        raise ValueError("Run inside the ESP-IDF environment")
    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp)
        rows = ["key,type,encoding,value"]
        for namespace, group in data.items():
            rows.append(f"{namespace},namespace,,")
            for key, value in group.items():
                # Keep commas and PEM newlines out of the CSV. Private inputs never in argv.
                (root / f"{key}.txt").write_bytes(value.encode())
                rows.append(f"{key},file,string,{key}.txt")
        (root / "input.csv").write_text("\n".join(rows) + "\n", encoding="ascii")
        subprocess.run([sys.executable, str(generator.resolve()), "generate",
                        "input.csv", "keys.bin", hex(SIZE)], cwd=root, check=True,
                       stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        blob = (root / "keys.bin").read_bytes()
        if len(blob) != SIZE:
            raise ValueError("Unexpected partition size")
        with os.fdopen(os.open(output, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o600), "wb") as file:
            file.write(blob)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--enrollment", type=Path, help="existing private clock-N.json, omit for Wi-Fi only")
    parser.add_argument("--output", type=Path, required=True)
    args = parser.parse_args()
    root = Path(__file__).resolve().parents[3]
    if args.output.suffix != ".bin" or args.output.resolve().is_relative_to(root):
        parser.error("Use a new private .bin outside this repository")
    try:
        record = None
        if args.enrollment:
            record = json.loads(args.enrollment.read_text(encoding="utf-8"))
            if args.enrollment.stem != record["device_id"]:
                raise ValueError("ID mismatch")
        warnings.simplefilter("error", getpass.GetPassWarning)
        generate(entries(input("Wi-Fi SSID: "), getpass.getpass("Wi-Fi password: "), record), args.output)
    except (OSError, KeyError, TypeError, ValueError, subprocess.SubprocessError, getpass.GetPassWarning):
        parser.error("Check credentials, ESP-IDF environment and new output path. No overwrite allowed.")
    print("Private luchkeys partition created. No device was flashed.")


if __name__ == "__main__":
    main()
