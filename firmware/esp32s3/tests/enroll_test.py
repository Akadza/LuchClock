"""Only synthetic credentials. The real generator runs inside the pinned IDF image."""
import os
from pathlib import Path
import sys
import tempfile
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "tools"))
from enroll import SIZE, entries, generate


class TestEnrollment(unittest.TestCase):
    def test_validation(self):
        for ssid, password in [("", "testonly"), ("x" * 33, "testonly"),
                               ("test", "short"), ("test", "nul\0test")]:
            with self.assertRaises(ValueError):
                entries(ssid, password)
        record = dict(version=1, device_id="clock-1", token="a"*64, address="127.0.0.1:8443", ca_pem="")
        with self.assertRaises(ValueError):
            entries("lab", "testonly", record)

    @unittest.skipUnless(os.environ.get("IDF_PATH"), "needs the IDF image")
    def test_partition(self):
        with tempfile.TemporaryDirectory() as tmp:
            out = Path(tmp) / "test.bin"
            data = entries("lab,1", "demo,only")
            generate(data, out)
            self.assertEqual(out.stat().st_size, SIZE)
            self.assertIn(b"lab,1\0", out.read_bytes())
            with self.assertRaises(FileExistsError):
                generate(data, out)


if __name__ == "__main__":
    unittest.main()
