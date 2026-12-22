"""Synthetic license fingerprints and blank scanner inputs."""
from contextlib import redirect_stdout
import hashlib
import io
from pathlib import Path
import runpy
import sys
import tempfile
import unittest
from unittest.mock import patch

from ops.security import scan


class ManifestEdges(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.license = self.root / "LICENSE"

    def manifest(self):
        # manifest.py is a script. Supply both Go listings without starting Go.
        module = "fixture.invalid/example"
        listings = [module + "\n", f"{module}\tv1.0.0\t{self.root}\n"]
        output = io.StringIO()
        with patch("subprocess.check_output", side_effect=listings), \
                patch.object(sys, "argv", ["manifest.py", "synthetic"]), redirect_stdout(output):
            runpy.run_path(str(Path(__file__).with_name("manifest.py")), run_name="__main__")
        return output.getvalue()

    def test_changed_license_no_longer_matches_original_manifest(self):
        original = b"invented license A\n"
        self.license.write_bytes(original)
        baseline = self.manifest()
        self.assertEqual(baseline, self.manifest())
        prefix = "fixture.invalid/example\tv1.0.0\tLICENSE\t"
        expected = hashlib.sha256(original).hexdigest()
        self.assertEqual(baseline.splitlines()[-1], prefix + expected)
        changed = b"invented license B\n"
        self.license.write_bytes(changed)
        current = self.manifest()
        self.assertNotEqual(current, baseline)
        self.assertEqual(current.splitlines()[-1], prefix + hashlib.sha256(changed).hexdigest())

    def test_missing_required_license(self):
        with self.assertRaises(SystemExit) as error:
            self.manifest()
        self.assertEqual(error.exception.code, "ERROR missing-license fixture.invalid/example")


class EmptyScan(unittest.TestCase):
    def test_blank_fixture_and_empty_inventory(self):
        for mode in ("--fixture", "--archive"):
            for _ in range(2):
                with self.subTest(mode=mode), patch.object(sys, "argv", ["scan", mode]), \
                        patch.object(sys, "stdin", io.TextIOWrapper(io.BytesIO())), \
                        patch.object(scan, "archive_files", return_value=iter(())) as files, \
                        redirect_stdout(io.StringIO()) as output:
                    self.assertEqual(scan.scan(), 0)
                    self.assertEqual(output.getvalue(), "")
                    self.assertEqual(files.call_count, int(mode == "--archive"))
