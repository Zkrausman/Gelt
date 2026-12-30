"""Exercise the isolated reader using only disposable synthetic publications."""
from argparse import Namespace
import hashlib
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

from ops.fleet import shadow_release_check as release
from ops.fleet.test_barbell_healthcheck import encoded, write
from ops.fleet.test_morning_brief import calibration


VERSION = "v1.2.3-rc.2+linux"
COMMIT = "abc123def456"
PIN = ("--expected-version", VERSION + "@" + COMMIT)
NOW = "2025-07-06T12:00:00Z"
OBSERVED = "2025-07-03T16:59:59.123456789Z"
HEALTH = "healthcheck.json"
STATE = "cobalt_state.json"
TAPE = "observed-at.txt"
CAL = "options.calibration.json"


def publish(root, at=OBSERVED, calibrated=True):
    names = """disk_ok books_conserved cobalt_inputs shadow_only etf_forward options_snapshots
               env_permissions barbell_forward options_audit options_observed_at options_ledger""".split()
    names.append("options_calibration" if calibrated else "cobalt_bench")
    health = dict(healthy=True, checks=dict.fromkeys(names, True), etf_status="current",
                  etf_lowvol_status="unavailable", barbell_status="current",
                  barbell_states=dict(fixed="active", invvol="active"))
    write(root / HEALTH, encoded(health))
    write(root / STATE, encoded(dict(build_version=VERSION, git_commit=COMMIT, tier3_locked=True,
                                     activation=False, shadow_only=True)))
    tape = ("a" * 64 + ".json=" + at + "\n").encode()
    write(root / TAPE, tape)
    if calibrated:
        companion = dict(calibration(), input_sha256=hashlib.sha256(tape).hexdigest())
        write(root / CAL, encoded(companion) + b"\n")


class ReleaseCheck(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.base = Path(temp.name)
        self.root = self.base / "state"
        self.root.mkdir(mode=0o700)
        publish(self.root)

    def cli(self, *extra, pin=PIN, now=NOW, root=None, status=0, rejected=False):
        command = [sys.executable, "-IS", release.__file__, "--state-dir", root or self.root, *pin]
        if now is not None:
            command.extend(["--as-of-utc", now])
        result = subprocess.run([*command, *extra], cwd=self.base, env={}, stdin=subprocess.DEVNULL,
                                capture_output=True, timeout=10)
        if rejected:
            self.assertIn(result.returncode, (1, 2))
            self.assertEqual(result.stdout, b"")
            self.assertIn(result.stderr, (b"Invalid shadow release evidence or target\n",
                                          b"Invalid shadow release arguments\n"))
            return
        self.assertEqual(result.returncode, status, result.stderr)
        self.assertEqual(result.stderr, b"")
        data = json.loads(result.stdout)
        self.assertEqual(result.stdout, json.dumps(data, sort_keys=True, separators=(",", ":")).encode() + b"\n")
        self.assertIs(data["passed"], status == 0)
        self.assertIs(data["tier3_locked"], True)
        self.assertIs(data["activation"], False)
        self.assertIs(data["shadow_only"], True)
        return data

    def change(self, name, **updates):
        path = self.root / name
        doc = json.loads(path.read_bytes())
        write(path, encoded(dict(doc, **updates)) + b"\n")

    def test_isolated_cli_is_deterministic_and_read_only(self):
        def snapshot():
            return {p.name: (p.read_bytes(), p.stat().st_ctime_ns) for p in self.root.iterdir()}

        before = snapshot()
        report = self.cli()
        self.assertEqual(report, self.cli(pin=("--expected-version", VERSION, "--expected-commit", COMMIT)))
        self.assertEqual(snapshot(), before)
        self.assertEqual(report["checks_passed"], 12)
        self.assertEqual(report["failed_checks"], [])
        self.assertEqual(report["required_session"], "2025-07-03")
        self.assertEqual(report["latest_session"], "2025-07-03")
        self.assertEqual(report["calibration"], "bound")
        self.assertEqual(report["rollback"], "not_requested")

    def test_same_version_wrong_commit_and_independent_version_drift(self):
        for version, commit in ((VERSION, "def456abc123"), (VERSION, COMMIT[:7]), ("v1.2.3", COMMIT)):
            with self.subTest(version=version, commit=commit):
                self.change(STATE, build_version=version, git_commit=commit)
                report = self.cli(status=1)
                self.assertIs(report["version_matches"], version == VERSION)
                self.assertIs(report["commit_matches"], commit == COMMIT)

    def test_bare_tag_cannot_attest_to_the_observed_revision(self):
        report = self.cli(pin=("--expected-version", VERSION), status=1)
        self.assertIs(report["version_matches"], True)
        self.assertIsNone(report["commit_matches"])

    def test_refuse_ambiguous_or_invalid_targets_without_echo(self):
        for pin in [(), ("--expected-version", "dev"), ("--expected-version", "v1.0.0@unknown"),
                    (*PIN, "--expected-commit", COMMIT), (*PIN, *PIN), (*PIN, "--secret", "sentinel"),
                    (*PIN, "--rollback-sha256", "0" * 64)]:
            self.cli(pin=pin, rejected=True)

    def test_twelve_named_checks_and_consistent_statuses(self):
        doc = json.loads((self.root / HEALTH).read_bytes())
        for name in doc["checks"]:
            with self.subTest(missing=name):
                partial = doc["checks"].copy()
                del partial[name]
                self.change(HEALTH, checks=partial)
                self.cli(rejected=True)
                self.change(HEALTH, checks=dict(partial, unknown=True))
                self.cli(rejected=True)
        for update in (dict(checks=dict(doc["checks"], disk_ok=1)),
                       dict(checks=dict(doc["checks"], disk_ok=False)),
                       dict(checks=dict(doc["checks"], cobalt_bench=True)),
                       dict(healthy=False), dict(etf_status="stale"), dict(barbell_status="invalid"),
                       dict(etf_lowvol_status="current"), dict(barbell_states={"fixed": "active"})):
            write(self.root / HEALTH, encoded(dict(doc, **update)))
            self.cli(rejected=True)

    def test_unhealthy_result_cannot_pass(self):
        checks = json.loads((self.root / HEALTH).read_bytes())["checks"]
        self.change(HEALTH, healthy=False, checks=dict(checks, disk_ok=False, options_snapshots=False))
        report = self.cli(status=1)
        self.assertEqual(report["failed_checks"], ["disk_ok", "options_snapshots"])
        self.assertEqual(report["checks_passed"], 10)
        self.change(HEALTH, healthy=False, checks=dict(checks, shadow_only=False))
        self.cli(rejected=True)

    def test_missing_inverted_and_non_boolean_locks(self):
        original = json.loads((self.root / STATE).read_bytes())
        for key in ("tier3_locked", "activation", "shadow_only"):
            for value in (None, not original[key], int(original[key])):
                doc = original.copy()
                if value is None:
                    del doc[key]
                else:
                    doc[key] = value
                write(self.root / STATE, encoded(doc))
                self.cli(rejected=True)

    def test_no_calibration_still_checks_the_required_session(self):
        (self.root / CAL).unlink()
        self.cli(rejected=True)  # Health still claims a calibrated generation.
        publish(self.root, calibrated=False)
        self.assertEqual(self.cli()["calibration"], "absent")
        publish(self.root, "2025-07-02T19:59:00Z", calibrated=False)
        self.assertIs(self.cli(status=1)["fresh"], False)

    def test_holiday_early_close_boundary_ignores_rewritten_mtime(self):
        publish(self.root, "2025-07-02T19:59:00Z")
        self.assertIs(self.cli(now="2025-07-03T16:59:59.999999999Z")["fresh"], True)
        for name in (TAPE, CAL):
            os.utime(self.root / name, (2000000000, 2000000000))
        for now in ("2025-07-03T17:00:00Z", NOW):
            report = self.cli(now=now, status=1)
            self.assertEqual(report["required_session"], "2025-07-03")
            self.assertEqual(report["latest_session"], "2025-07-02")
            self.assertIs(report["fresh"], False)
        publish(self.root)
        for name in (TAPE, CAL):
            os.utime(self.root / name, (1, 1))
        self.assertIs(self.cli()["fresh"], True)

    def test_clock_must_be_in_session_and_bound_to_the_companion(self):
        for at in ("2025-07-04T15:00:00Z", "2025-07-03T17:00:00.000000001Z",
                   "2025-07-03T13:29:59Z", "2025-07-07T15:00:00Z", "bad"):
            publish(self.root, at)
            self.cli(rejected=True)
        publish(self.root)
        self.cli(now="2025-07-03T16:59:59.123456788Z", rejected=True)
        self.cli(now="2024-12-31T21:00:00Z", rejected=True)
        self.change(CAL, input_sha256="0" * 64)
        self.cli(rejected=True)
        publish(self.root)
        self.change(CAL, tier3_locked=False)
        self.cli(rejected=True)

    def test_observation_tape_is_canonical_and_required(self):
        path = self.root / TAPE
        last = path.read_bytes()
        previous = ("b" * 64 + ".json=2025-07-02T19:59:59Z\n").encode()
        write(path, last + previous)
        self.change(CAL, input_sha256=hashlib.sha256(previous + last).hexdigest())
        self.assertIs(self.cli()["fresh"], True)
        for invalid in (last + last, previous + previous, b"", b"bad"):
            write(path, invalid)
            self.cli(rejected=True)
        path.unlink()
        self.cli(rejected=True)

    def test_rollback_mode_is_not_identity_and_code_never_runs(self):
        backup = self.root / "previous"
        raw = b"#!/bin/sh\necho executed > marker\n"
        backup.write_bytes(raw)
        backup.chmod(0o700)
        args = ("--rollback-bin", backup)
        digest = hashlib.sha256(raw).hexdigest()
        self.assertEqual(self.cli(*args, status=1)["rollback"], "unverified")
        verified = (*args, "--rollback-sha256", digest)
        self.assertEqual(self.cli(*verified)["rollback"], "verified")
        self.assertFalse((self.base / "marker").exists())
        self.assertEqual(backup.read_bytes(), raw)
        backup.write_bytes(raw + b"exit 0\n")
        self.assertEqual(self.cli(*verified, status=1)["rollback"], "mismatch")
        backup.chmod(0o600)
        self.cli(*verified, rejected=True)
        backup.unlink()
        self.cli(*verified, rejected=True)

    def test_rollback_owner_execute_allows_0755_but_refuses_unsafe_modes(self):
        backup = self.root / "previous"
        backup.write_bytes(b"synthetic-rollback")
        args = ("--rollback-bin", backup, "--rollback-sha256", hashlib.sha256(b"synthetic-rollback").hexdigest())
        for mode in (0o755, 0o500):
            backup.chmod(mode)
            self.assertEqual(self.cli(*args)["rollback"], "verified")
        for mode in (0o655, 0o775, 0o757, 0o4755, 0o2755, 0o1755):
            backup.chmod(mode)
            self.cli(*args, rejected=True)

    def test_external_rollback_requires_private_non_sensitive_path(self):
        backup = self.base / "old"
        backup.write_bytes(b"fixture")
        backup.chmod(0o700)
        pin = ("--rollback-sha256", hashlib.sha256(b"fixture").hexdigest())
        self.assertEqual(self.cli("--rollback-bin", backup, *pin)["rollback"], "verified")
        for name in ("credentials.json", ".env", "private.key", "api-token"):
            alias = self.base / name
            backup.rename(alias)
            self.cli("--rollback-bin", alias, *pin, rejected=True)
            alias.rename(backup)
        os.link(backup, self.base / "alias")
        self.cli("--rollback-bin", backup, *pin, rejected=True)

    def test_refuse_sensitive_keys_including_nested_objects(self):
        for name, keys, field in [(HEALTH, [], "password"), (HEALTH, ["checks"], "token"),
                                  (STATE, [], "apiKey"), (CAL, ["roots", "QQQ"], "Authorization")]:
            path = self.root / name
            original = path.read_bytes()
            doc = row = json.loads(original)
            for key in keys:
                row = row[key]
            row[field] = "do-not-echo"
            write(path, encoded(doc) + b"\n")
            self.cli(rejected=True)
            write(path, original)

    def test_refuse_symlinks_including_dangling_and_ancestors(self):
        for name in (HEALTH, STATE, TAPE, CAL):
            path = self.root / name
            outside = self.base / "outside"
            path.rename(outside)
            path.symlink_to(outside)
            self.cli(rejected=True)
            path.unlink()
            outside.rename(path)
        alias = self.base / "alias"
        alias.symlink_to(self.base)
        self.cli(root=alias / self.root.name, rejected=True)
        backup = self.base / "old"
        backup.write_bytes(b"synthetic")
        backup.chmod(0o700)
        self.cli("--rollback-bin", alias / backup.name, rejected=True)
        link = self.root / "previous"
        link.symlink_to(backup)
        self.cli("--rollback-bin", link, rejected=True)
        backup.unlink()
        self.cli("--rollback-bin", link, rejected=True)

    def test_malformed_unsafe_or_missing_publications(self):
        path = self.root / STATE
        raw = path.read_bytes()
        for bad in (b"{", b"\xff", b" " * 4097, raw.replace(b"{", b'{"activation":false,'),
                    raw.replace(b"false", b"NaN")):
            write(path, bad)
            self.cli(rejected=True)
        write(path, raw)
        path.chmod(0o644)
        self.cli(rejected=True)
        path.chmod(0o600)
        os.link(path, self.base / "extra")
        self.cli(rejected=True)
        path.unlink()
        self.cli(rejected=True)

    def test_detect_replacement_before_reporting(self):
        args = Namespace(state_dir=str(self.root), expected_version=VERSION, expected_commit=COMMIT,
                         as_of_utc=NOW, rollback_bin=None, rollback_sha256=None)

        def replace(*_):
            new = self.base / "replacement"
            write(new, (self.root / STATE).read_bytes())
            new.replace(self.root / STATE)
            return "not_requested"

        with patch.object(release, "rollback", side_effect=replace), self.assertRaises(ValueError):
            release.evaluate(args)


if __name__ == "__main__":
    unittest.main()
