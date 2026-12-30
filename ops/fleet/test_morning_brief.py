"""Exercise the isolated CLI against disposable, invented fixtures only."""
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

from ops.fleet import morning_brief as brief
from ops.fleet.test_barbell_healthcheck import boundary_receipt, encoded, receipt, write


VERSION = "v1.2.3-rc.2+linux"
COMMIT = "abc123def456"
TARGET = ("--expected-version", VERSION, "--expected-commit", COMMIT)
OPTION = "options-audit/options.calibration.json"
FIXED = "barbell-forward/barbell.forward.json"
CAPPED = "barbell-forward/barbell.cappedcore.invvol.forward.json"


def calibration():
    empty = dict(samples=0, rejected_zero_bid=0, rejected_wide_spread=0, median_spread_drag_bps=None,
                 p90_spread_drag_bps=None, min_underlying_move_usd=None, natural_debit_usd=None,
                 natural_close_usd=None)
    spy = dict(empty, samples=4, median_spread_drag_bps="4000/7", p90_spread_drag_bps="2000/3",
               min_underlying_move_usd=0.15, natural_debit_usd=0.5, natural_close_usd=0.35)
    return dict(schema="gelt.options.calibration.v1", audit_sha256="a"*64, input_sha256="b"*64,
                tier3_locked=True, route="ROUTE_SHADOW_ONLY", qualification="NOT_QUALIFIED",
                options_live_unlock_usd="2500.00", feed="indicative", disclaimer="Indicative != OPRA",
                contract_terms_status="UNVERIFIED_CONTRACT_TERMS", close_dte=2,
                roots=dict(SPY=spy, QQQ=empty, IBIT=empty))


def fixture(root):
    for folder in ("options-audit", "barbell-forward"):
        (root / folder).mkdir(mode=0o700)
    checks = dict(disk_ok=True, books_conserved=True, cobalt_inputs=True, shadow_only=True,
                  etf_forward=True, options_snapshots=True, env_permissions=True, barbell_forward=True,
                  options_calibration=True)
    health = dict(healthy=True, checks=checks, barbell_status="current", etf_status="current",
                  etf_lowvol_status="unavailable", barbell_states=dict(fixed="active", invvol="active"))
    write(root / "healthcheck.json", encoded(health))
    write(root / "cobalt.json", encoded(dict(method="GET", status=200, url="http://127.0.0.1:8090/api/state",
                                            body=dict(build_version=VERSION, git_commit=COMMIT))))
    for i, suffix in enumerate(("", ".invvol")):
        row = receipt(i)
        write(root / f"barbell-forward/barbell{suffix}.forward.json", encoded(row))
        row.update(strategy="barbell500-lowvol-capped-core-" + row["mode"], drawdown_episodes=[],
                   equity="500.00", max_dd_pct="0.000000", etf_held="", crypto_held="")
        write(root / f"barbell-forward/barbell.cappedcore{suffix}.forward.json", encoded(row))
    write(root / OPTION, encoded(calibration()) + b"\n")


class MorningBrief(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.base = Path(temp.name)
        self.root = self.base / "fixtures"
        self.root.mkdir(mode=0o700)
        fixture(self.root)

    def cli(self, *args, target=TARGET, root=None, refused=False):
        run = subprocess.run([sys.executable, "-IS", brief.__file__, "--fixture-root", root or self.root,
                              *target, *args], env={}, cwd=self.base, stdin=subprocess.DEVNULL,
                             capture_output=True, timeout=10)
        if refused:
            self.assertIn(run.returncode, (1, 2), run.stderr)
            self.assertEqual(run.stdout, b"")
            self.assertIn(run.stderr, (b"Invalid morning brief fixtures or target\n",
                                       b"Invalid morning brief arguments\n"))
        else:
            self.assertEqual(run.returncode, 0, run.stderr)
            self.assertEqual(run.stderr, b"")
        return run.stdout

    def change(self, name, **fields):
        path = self.root / name
        write(path, encoded(dict(json.loads(path.read_bytes()), **fields)) + b"\n")

    def test_canonical_formats_no_writes_and_locks(self):
        def snapshot():
            return {f.relative_to(self.root): (f.read_bytes(), f.stat().st_ctime_ns)
                    for f in self.root.rglob("*") if f.is_file()}

        before = snapshot()
        raw = self.cli()
        data = json.loads(raw)
        self.assertEqual(raw, json.dumps(data, sort_keys=True, separators=(",", ":")).encode() + b"\n")
        self.assertEqual(raw, self.cli("--format", "json", target=("--expected-version", VERSION+"@"+COMMIT)))
        self.assertEqual(data["flags"], [])
        self.assertIs(data["healthcheck"]["healthy"], True)
        self.assertIs(data["tier3_locked"], True)
        self.assertIs(data["activation"], False)
        self.assertEqual(data["options_live_unlock_usd"], "2500.00")
        self.assertEqual(data["barbell"], dict(fixed="active", invvol="active", as_of="2025-07-03T00:00:00Z",
                                               capped_core=dict(fixed="active", invvol="active")))
        options = data["options_calibration"]
        self.assertEqual(options["status"], "check_passed")
        self.assertEqual(options["roots"]["SPY"]["min_underlying_move_usd"], "0.15")
        md = self.cli("--format", "markdown")
        self.assertEqual(md, self.cli("--format", "markdown"))
        for expected in ('tier3_locked: true', 'activation: false', 'options_live_unlock_usd: "2500.00"',
                         "| fixed | active | active |", "| invvol | active | active |",
                         "| SPY | 4 | 4000/7 | 2000/3 | 0.15 |", "check_passed", VERSION, COMMIT):
            self.assertIn(expected, md.decode())
        self.assertEqual(snapshot(), before)

    def test_version_or_commit_alone_trips_stale_binary(self):
        for version, commit in [(VERSION[:-1], COMMIT), (VERSION, COMMIT[:7]), ("dev-dirty", "unknown")]:
            with self.subTest(version=version, commit=commit):
                self.change("cobalt.json", body=dict(build_version=version, git_commit=commit))
                data = json.loads(self.cli())
                self.assertEqual(data["flags"], ["STALE_BINARY"])
                self.assertIs(data["binary"]["version_matches"], version == VERSION)
                self.assertIs(data["binary"]["commit_matches"], commit == COMMIT)
                self.assertIn(b"STALE_BINARY", self.cli("--format", "markdown"))
                self.assertIs(data["activation"], False)

    def test_missing_or_ambiguous_pin_is_not_a_match(self):
        for target in [("--expected-version", VERSION), ("--expected-version", VERSION+"@"+COMMIT,
                       "--expected-commit", COMMIT), (*TARGET, "--expected-version", VERSION),
                       ("--expected-version", "v1.0.0@unknown")]:
            with self.subTest(target=target):
                self.cli(target=target, refused=True)

    def test_absent_and_unchecked_calibration(self):
        checks = dict(shadow_only=True, disk_ok=True, books_conserved=True, cobalt_inputs=True)
        write(self.root / "healthcheck.json", encoded(dict(healthy=True, checks=checks)))
        self.assertEqual(json.loads(self.cli())["options_calibration"]["status"], "unchecked")
        (self.root / OPTION).unlink()
        data = json.loads(self.cli())
        self.assertEqual(data["options_calibration"], {"status": "absent"})
        self.assertEqual(data["flags"], [])
        (self.root / "options-audit").rmdir()
        self.assertEqual(json.loads(self.cli()), data)
        self.assertIn(b"absent", self.cli("--format", "markdown"))

    def test_unhealthy_and_halted_are_reported(self):
        halted = boundary_receipt("425", "0.15", trips=1)
        write(self.root / FIXED, encoded(halted))
        checks = json.loads((self.root / "healthcheck.json").read_bytes())["checks"]
        self.change("healthcheck.json", healthy=False, checks=dict(checks, options_calibration=False),
                    barbell_states=dict(fixed="breaker_halted", invvol="active"))
        data = json.loads(self.cli())
        self.assertEqual(data["flags"], ["UNHEALTHY", "BARBELL_INACTIVE"])
        self.assertEqual(data["barbell"]["fixed"], "breaker_halted")
        self.assertEqual(data["options_calibration"]["status"], "check_failed")
        self.assertIs(data["tier3_locked"], True)
        self.assertIs(data["activation"], False)

    def test_refuse_sensitive_fields_at_every_level(self):
        for name, keys, field in [("healthcheck.json", [], "password"), ("healthcheck.json", ["checks"], "api_key"),
                                  ("cobalt.json", ["body"], "accessToken"), (FIXED, [], "secret"),
                                  (CAPPED, [], "private-key"), (OPTION, ["roots", "SPY"], "Authorization")]:
            with self.subTest(name=name, field=field):
                path = self.root / name
                original = path.read_bytes()
                doc = node = json.loads(original)
                for key in keys:
                    node = node[key]
                node[field] = "synthetic-sensitive-sentinel"
                write(path, encoded(doc) + (b"\n" if name == OPTION else b""))
                self.cli(refused=True)
                self.cli("--format", "markdown", refused=True)
                write(path, original)

    def test_refuse_symlinks_including_optional_and_parent(self):
        for name in ("healthcheck.json", "barbell-forward", OPTION, "options-audit"):
            with self.subTest(name=name):
                source = self.root / name
                outside = self.base / "outside"
                source.rename(outside)
                source.symlink_to(outside)
                self.cli(refused=True)
                source.unlink()
                outside.rename(source)
        alias = self.base / "alias"
        alias.symlink_to(self.base)
        self.cli(root=alias / self.root.name, refused=True)
        (self.root / OPTION).unlink()
        (self.root / OPTION).symlink_to(self.base / "absent")
        self.cli(refused=True)

    def test_refuse_malformed_or_missing_inputs(self):
        for raw in (b"{", b"\xff", b'{"checks":{"disk_ok":true},"healthy":false,"healthy":true}',
                    b'{"checks":{"disk_ok":NaN},"healthy":true}', b'{"checks":{},"healthy":true}'):
            write(self.root / "healthcheck.json", raw)
            self.cli(refused=True)
        (self.root / "healthcheck.json").unlink()
        self.cli(refused=True)

    def test_refuse_partial_health_even_when_supplied_checks_pass(self):
        path = self.root / "healthcheck.json"
        full = json.loads(path.read_bytes())
        for extra in ({}, {"barbell_status": "stale"}):
            write(path, encoded(dict(healthy=True, checks={"disk_ok": True}, **extra)))
            self.cli(refused=True)
        for missing in ("disk_ok", "books_conserved", "cobalt_inputs", "shadow_only", "etf_forward",
                        "options_snapshots", "env_permissions", "barbell_forward"):
            checks = full["checks"].copy()
            del checks[missing]
            write(path, encoded(dict(full, checks=checks)))
            self.cli(refused=True)
        checks = dict(full["checks"], barbell_forward=False)
        write(path, encoded(dict(full, healthy=False, checks=checks, barbell_status="stale")))
        self.assertEqual(json.loads(self.cli())["flags"], ["UNHEALTHY"])

    def test_refuse_changed_generation_and_false_health(self):
        self.change("healthcheck.json", healthy=False)
        self.cli(refused=True)
        self.change("healthcheck.json", healthy=True, barbell_status="stale")
        self.cli(refused=True)
        self.change("healthcheck.json", barbell_status="current", barbell_states=dict(fixed="warmup", invvol="active"))
        self.cli(refused=True)
        self.change("healthcheck.json", barbell_states=dict(fixed="active", invvol="active"))
        path = self.root / CAPPED
        write(path, encoded(dict(json.loads(path.read_bytes()), crypto_tape_sha256="d"*64)))
        self.cli(refused=True)

    def test_refuse_extra_files_links_and_changed_publications(self):
        extra = self.root / "unexpected.json"
        write(extra, b"{}")
        self.cli(refused=True)
        extra.unlink()
        other = self.base / "alias"
        other.hardlink_to(self.root / "cobalt.json")
        self.cli(refused=True)
        other.unlink()
        verify = brief.stage.Evidence.verify

        def change_before_verify(files):
            self.change("healthcheck.json", healthy=False)
            verify(files)

        with patch.object(brief.stage.Evidence, "verify", change_before_verify), self.assertRaises(ValueError):
            brief.evaluate(self.root, VERSION, COMMIT)

    def test_plain_stamp_and_malformed_optional_fixture(self):
        write(self.root / "cobalt.json", encoded(dict(build_version=VERSION, git_commit=COMMIT)))
        self.assertEqual(json.loads(self.cli())["flags"], [])
        for raw in (b"{\n", b"null\n", b'{"roots":{},"roots":{}}\n'):
            write(self.root / OPTION, raw)
            self.cli(refused=True)

    def test_refuse_calibration_tampering(self):
        path = self.root / OPTION
        for change in [dict(tier3_locked=1), dict(options_live_unlock_usd="0.00"),
                       dict(activation=True), dict(roots={}), dict(feed="other")]:
            write(path, encoded(dict(calibration(), **change)) + b"\n")
            self.cli(refused=True)
        for change in [dict(samples=True), dict(median_spread_drag_bps=-1), dict(natural_close_usd=0)]:
            doc = calibration()
            doc["roots"]["SPY"].update(change)
            write(path, encoded(doc) + b"\n")
            self.cli(refused=True)

    def test_no_host_or_subprocess_lookup(self):
        with (patch("os.getenv", side_effect=AssertionError), patch("os.environ", {}),
             patch("subprocess.run", side_effect=AssertionError), patch("socket.socket", side_effect=AssertionError),
             patch.object(Path, "home", side_effect=AssertionError)):
            self.assertEqual(brief.evaluate(self.root, VERSION, COMMIT)["flags"], [])


if __name__ == "__main__":
    unittest.main()
