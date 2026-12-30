"""Exercise only synthetic executables, private fixtures and a socket-free Cobalt double."""
from contextlib import redirect_stdout
import io
import json
import os
from pathlib import Path
import stat
import tempfile
import unittest
from unittest.mock import patch

from ops.fleet import upgrade_shadow_binary as upgrade


VERSION = "v1.2.3-rc.2+linux"
COMMIT = "abc123def456"
STAMP = f"gelt-shadow-fleet {VERSION} (commit {COMMIT}, built 2026-01-01T00:00:00Z)"


class UpgradeTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory(dir="/tmp", prefix="gelt-upgrade-")
        self.addCleanup(temp.cleanup)
        self.root = root = Path(temp.name)
        self.installed = root / "gelt-shadow-fleet"
        self.backup = root / "gelt-shadow-fleet.previous"
        self.candidate = root / "candidate"
        self.installed.write_bytes(b"#!/bin/sh\nexit 1\n")
        self.installed.chmod(0o700)
        self.original = self.installed.read_bytes()
        self.inode = self.installed.stat().st_ino
        self.write_candidate(STAMP)
        (root / "state").mkdir(mode=0o700)
        self.marker = root / "state" / "marker"
        self.marker.write_text("untouched")
        self.health = root / "healthcheck.py"
        self.health.write_text("""
from pathlib import Path
import sys
assert sys.argv[1:] == ["--shadow-root", str(Path.cwd())]
assert Path("gelt-shadow-fleet").read_bytes() == Path("candidate").read_bytes()
assert Path("gelt-shadow-fleet.previous").is_file()
print('{"healthy":true}')
""")
        self.health.chmod(0o700)
        self.exchange = root / "cobalt.json"
        self.reply = {"method": "GET", "url": "http://127.0.0.1:8090/api/state", "status": 200,
                      "body": {"build_version": VERSION, "git_commit": COMMIT}}
        self.exchange.write_text(json.dumps(self.reply))
        self.exchange.chmod(0o600)
        self.socket = self.enterContext(patch("socket.socket", side_effect=AssertionError))

    def write_candidate(self, stamp):
        self.candidate.write_text(
            '#!/bin/sh\n[ "$#" = 1 ] && [ "$1" = -version ] || exit 2\n'
            f"echo '{stamp}'\n"
        )
        self.candidate.chmod(0o700)

    def invoke(self, status, *flags, version=VERSION, commit=COMMIT):
        out = io.StringIO()
        with redirect_stdout(out):
            code = upgrade.main(["--fixture-root", str(self.root), "--expected-version", version,
                                 "--expected-commit", commit, *flags])
        self.socket.assert_not_called()
        receipt = json.loads(out.getvalue())
        self.assertEqual(receipt["status"], status, receipt)
        self.assertEqual(code, 0 if status in ("upgraded", "dry_run") else 1)
        self.assertEqual(self.marker.read_text(), "untouched")
        self.assertEqual(list(self.marker.parent.iterdir()), [self.marker])
        if status in ("rolled_back", "rejected", "dry_run"):
            self.assertEqual(self.installed.stat().st_ino, self.inode)
            self.assertEqual(self.installed.read_bytes(), self.original)
            self.assertEqual(stat.S_IMODE(self.installed.stat().st_mode), 0o700)
        return receipt

    def test_upgrade(self):
        receipt = self.invoke("upgraded", "--apply")
        self.assertEqual(receipt["backup"], self.backup.name)
        self.assertEqual(self.backup.stat().st_ino, self.inode)
        self.assertEqual(self.backup.read_bytes(), self.original)
        self.assertEqual(self.installed.read_bytes(), self.candidate.read_bytes())
        for binary in (self.installed, self.backup):
            self.assertEqual(stat.S_IMODE(binary.stat().st_mode), 0o700)

    def test_default_and_explicit_dry_run(self):
        self.write_candidate(f"gelt-shadow-fleet {VERSION} (commit {COMMIT})")
        before = set(self.root.iterdir())
        for flags in ([], ["--dry-run"]):
            self.invoke("dry_run", *flags)
            self.assertEqual(set(self.root.iterdir()), before)
        self.write_candidate("bad")
        self.invoke("rejected")

    def test_bad_provenance(self):
        for stamp, version, commit in (
            ("wrong-command " + STAMP, VERSION, COMMIT),
            (STAMP, "v1.2.4", COMMIT),
            (STAMP, VERSION, "abc123d"),
            (STAMP + "\nextra", VERSION, COMMIT),
            (STAMP.replace(COMMIT, "unknown"), VERSION, "unknown"),
            *((STAMP.replace(VERSION, bad), bad, COMMIT) for bad in ("dev", "v01.2.3", "1.0.0-02")),
        ):
            with self.subTest(stamp=stamp, version=version, commit=commit):
                self.write_candidate(stamp)
                receipt = self.invoke("rejected", "--apply", version=version, commit=commit)
                self.assertEqual(receipt["phase"], "version")
                self.assertFalse(self.backup.exists())

    def test_health_failure(self):
        for script in ('raise SystemExit(1)', 'print(\'{"healthy":false}\')'):
            self.health.write_text(script)
            receipt = self.invoke("rolled_back", "--apply")
            self.assertEqual(receipt["phase"], "healthcheck")
            self.assertFalse(self.backup.exists())

    def test_cobalt_failure(self):
        for data in ({"build_version": VERSION, "git_commit": COMMIT[:7]},
                     {"build_version": "v1.2.3", "git_commit": COMMIT}, {}, None):
            self.exchange.write_text(json.dumps(dict(self.reply, body=data)))
            receipt = self.invoke("rolled_back", "--apply")
            self.assertEqual(receipt["phase"], "cobalt")
            self.assertFalse(self.backup.exists())
        for change in ({"status": 302}, {"url": "http://example.invalid/api/state"}, {"method": "POST"}):
            self.exchange.write_text(json.dumps(dict(self.reply, **change)))
            self.invoke("rolled_back", "--apply")
        self.exchange.write_text("truncated")
        self.invoke("rolled_back", "--apply")

    def test_missing_destination_during_check(self):
        self.health.write_text('import os\nos.unlink("gelt-shadow-fleet")\nraise SystemExit(1)')
        self.invoke("rolled_back", "--apply")
        self.assertFalse(self.backup.exists())

    def test_install_failure(self):
        with patch.object(os, "replace", side_effect=OSError):
            receipt = self.invoke("rolled_back", "--apply")
        self.assertEqual(receipt["phase"], "install")
        self.assertFalse(self.backup.exists())

    def test_failed_restore_reports_recovery_copy(self):
        replace = os.replace

        def fail_restore(src, dst):
            if src == self.backup:
                raise OSError
            replace(src, dst)

        self.exchange.write_text(json.dumps(dict(self.reply, status=500)))
        with patch.object(os, "replace", side_effect=fail_restore):
            receipt = self.invoke("rollback_failed", "--apply")
        self.assertEqual(receipt["backup"], self.backup.name)
        self.assertEqual(self.backup.read_bytes(), self.original)
        self.assertEqual(self.installed.read_bytes(), self.candidate.read_bytes())

    def test_apply_requires_injected_checks(self):
        for path in (self.health, self.exchange):
            with self.subTest(path=path):
                saved = path.rename(path.with_suffix(".saved"))
                receipt = self.invoke("rejected", "--apply")
                self.assertEqual(receipt["phase"], "preflight")
                self.assertFalse(self.backup.exists())
                saved.rename(path)

    def test_unsafe_paths(self):
        self.root.chmod(0o755)
        self.invoke("rejected", "--apply")
        self.root.chmod(0o700)
        self.backup.symlink_to(self.marker)
        self.invoke("rejected", "--apply")
        self.assertTrue(self.backup.is_symlink())
        self.backup.unlink()
        self.candidate.unlink()
        self.candidate.symlink_to(self.installed)
        self.invoke("rejected", "--apply")
