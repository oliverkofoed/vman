from pathlib import Path
import tempfile
import unittest
from unittest.mock import Mock, patch

import preflight


class Checks(unittest.TestCase):
    def setUp(self):
        self.host = "host.example.ts.net"
        self.status = {
            "BackendState": "Running",
            "CertDomains": [self.host],
            "Self": {"DNSName": self.host + ".", "TailscaleIPs": ["fd7a::1", "100.72.33.4"]},
        }

    def test_https_name_and_address(self):
        self.assertEqual(preflight.dashboard_address(self.status),
                         (self.host, "100.72.33.4"))
        for changes in ({"BackendState": "Stopped"}, {"Self": {}},
                        {"CertDomains": ["elsewhere.ts.net"]}):
            with self.assertRaises(RuntimeError):
                preflight.dashboard_address({**self.status, **changes})

    @patch("preflight.os.statvfs", return_value=Mock(f_bavail=1024, f_frsize=4096))
    def test_insufficient_space(self, stat):
        with self.assertRaisesRegex(RuntimeError, "4 GiB"):
            preflight.check_storage(Path("/unused"))

    def test_missing_master_key(self):
        with tempfile.TemporaryDirectory() as root:
            directory = Path(root) / "machines"
            directory.mkdir()
            (directory / "vman.db").touch()
            with self.assertRaisesRegex(RuntimeError, "master.key"):
                preflight.check_storage(Path(root))
            self.assertEqual(list(directory.iterdir()), [directory / "vman.db"])


if __name__ == "__main__":
    unittest.main()
