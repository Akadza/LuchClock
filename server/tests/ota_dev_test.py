import importlib.util
import pathlib
import tempfile
import unittest
from types import SimpleNamespace
import shlex
from unittest.mock import patch

spec = importlib.util.spec_from_file_location("ota_dev", pathlib.Path(__file__).parents[1] / "tools" / "ota_dev.py")
ota = importlib.util.module_from_spec(spec)
spec.loader.exec_module(ota)


def image(signed=True):
    data = bytearray(8192)
    data[0] = 0xe9
    data[12] = 9
    data[32:36] = b"\x32\x54\xcd\xab"
    data[48:53] = b"dev-1"
    data[80:89] = b"luchclock"
    if signed:
        data[4096:4098] = b"\xe7\x02"
    return data


class DevTest(unittest.TestCase):
    def test_metadata_and_signature_marker(self):
        with tempfile.TemporaryDirectory() as tmp:
            p = pathlib.Path(tmp) / "app.bin"
            p.write_bytes(image())
            self.assertEqual(ota.inspect(p)[:2], ("dev-1", True))
            p.write_bytes(image(False))
            self.assertEqual(ota.inspect(p)[:2], ("dev-1", False))
            b = image()
            b[12] = 0
            p.write_bytes(b)
            with self.assertRaises(ValueError):
                ota.inspect(p)

    def test_ssh_uses_explicit_target_and_shell_quoting(self):
        a = SimpleNamespace(host="remchi@192.168.3.86", remote_tool="/a b/tool",
                            remote_dir="/private/ota", remote_espsecure="/usr/bin/espsecure", device=None)
        cmd = ota.remote_args(a)
        self.assertIn("StrictHostKeyChecking=yes", cmd)
        self.assertEqual(shlex.split(cmd[-1]), ["/a b/tool", "import", "-stdin", "-channel", "test", "-dir", "/private/ota", "-espsecure", "/usr/bin/espsecure"])
        a.device = "clock-2"
        self.assertEqual(shlex.split(ota.remote_args(a)[-1])[-2:], ["-device", "clock-2"])
        a.host = "-oProxyCommand=bad"
        with self.assertRaises(ValueError):
            ota.remote_args(a)

    def test_upload_one_signed_image_without_key(self):
        with tempfile.TemporaryDirectory() as tmp:
            p = pathlib.Path(tmp) / "app.bin"
            p.write_bytes(image())
            with patch.object(ota.sys, "argv", ["ota_dev.py", "--image", str(p)]), patch.object(ota.subprocess, "run") as run:
                def check(cmd, stdin, **kwargs):
                    self.assertEqual(cmd[0], "ssh")
                    self.assertEqual(stdin.read(), image())
                    self.assertNotIn("-device", cmd[-1])
                run.side_effect = check
                self.assertEqual(ota.main(), 0)
                run.assert_called_once()
            p.write_bytes(image(False))
            with patch.object(ota.sys, "argv", ["ota_dev.py", "--image", str(p)]), patch.object(ota.subprocess, "run") as run:
                self.assertEqual(ota.main(), 1)
                run.assert_not_called()


if __name__ == "__main__":
    unittest.main()
