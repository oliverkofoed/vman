"""Argument and path checks that exit before any privileged installation."""
from pathlib import Path
import subprocess
import tempfile
import unittest


ROOT = Path(__file__).resolve().parents[1]


class InstallArguments(unittest.TestCase):
    def rejected(self, command, *args, message):
        # --check ensures even an unexpectedly accepted option cannot install.
        result = subprocess.run(
            [str(ROOT / command), "--check", *args],
            text=True, capture_output=True, timeout=10,
        )
        self.assertNotEqual(result.returncode, 0)
        self.assertIn(message, result.stderr)

    def test_custom_path_only_for_builds(self):
        self.rejected("install.sh", "--machines-dir", "/data/machines",
                      message="requires --build-only")

    def test_rebuild_validates_custom_paths(self):
        for path in ("/", "relative", "/dir with spaces"):
            with self.subTest(path=path):
                self.rejected("build.sh", "--machines-dir", path,
                              message="absolute machine directory")
        with tempfile.TemporaryDirectory() as temp:
            path = Path(temp).resolve() / "machines"
            self.rejected("build.sh", "--machines-dir", str(path),
                          message="must exist")
            path.symlink_to(path.parent)
            self.rejected("build.sh", "--machines-dir", str(path),
                          message="symlinks")
