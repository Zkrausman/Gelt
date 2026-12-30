"""Offline template, private publication and compiled options audit checks."""
from configparser import ConfigParser
from datetime import datetime, timedelta, timezone
import hashlib
import json
import os
from pathlib import Path
import shlex
import shutil
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

from ops.fleet import healthcheck as h


UNITS = Path(__file__).with_name("systemd")
SERVICE = "gelt-options-audit.service"
TIMER = "gelt-options-audit.timer"
COMMAND = ["/usr/bin/env", "-i", "./gelt-shadow-fleet", "-op", "audit-options-corpus",
           "-dir", "%h/.local/state/gelt-shadow/options-snapshots",
           "-observed-at-file", "%h/.local/state/gelt-shadow/options-audit/observed-at.txt",
           "-out", "%h/.local/state/gelt-shadow/options-audit/options.audit.json"]

LEDGER = COMMAND[:4] + ["options-forward-ledger"] + COMMAND[5:9] + [
    "-roots", "SPY,QQQ,IBIT", "-spots", "SPY=101,QQQ=101,IBIT=101", "-cash", "500",
    "-fee", "0.655", "-close-dte", "2", "-out", "%h/.local/state/gelt-shadow/options-audit/options.ledger.json"]
NOW = datetime(2025, 2, 7, 21, 15, tzinfo=timezone.utc)


def config(name):
    unit = ConfigParser(interpolation=None)
    unit.read(UNITS / name)
    return unit


def encode(value):
    return json.dumps(value, separators=(",", ":")).encode()


class AuditHealth(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.home = Path(tmp.name).resolve()
        self.enterContext(patch.object(Path, "home", return_value=self.home))
        self.root = self.home / ".local/state/gelt-shadow"
        self.folder = self.root / "options-audit"
        self.path = self.folder / "options.audit.json"
        self.clock = self.folder / "observed-at.txt"
        self.ledger = self.folder / "options.ledger.json"
        self.captures = self.root / "options-snapshots"

    def publish(self, path, raw=b"private-canary"):
        self.folder.mkdir(parents=True, mode=0o700, exist_ok=True)
        path.write_bytes(raw)
        path.chmod(0o600)

    def test_template_contract(self):
        svc = config(SERVICE)["Service"]
        self.assertEqual(shlex.split(svc["ExecStart"]), COMMAND)
        self.assertEqual(shlex.split(svc["ExecStartPost"]), LEDGER)
        self.assertEqual(dict(svc), dict(type="oneshot", workingdirectory="%h/.local/state/gelt-shadow",
                         statedirectory="gelt-shadow/options-audit", statedirectorymode="0700",
                         execstart=" ".join(COMMAND), execstartpost=" ".join(LEDGER),
                         umask="0077", nonewprivileges="yes",
                         protectsystem="strict", privatetmp="yes", privatenetwork="yes",
                         restrictaddressfamilies="AF_UNIX", standardoutput="null"))
        timer = config(TIMER)
        self.assertEqual(dict(timer["Timer"]), dict(oncalendar="Mon..Fri *-*-* 21:15:00 UTC",
                         persistent="true", unit=SERVICE))
        self.assertEqual(timer["Install"]["WantedBy"], "timers.target")
        units = self.home / "units"
        shutil.copytree(UNITS, units)
        self.assertTrue(h.templates(units))
        for name in (SERVICE, TIMER, "gelt-options-snapshot.service",
                     "gelt-barbell-lifecycle.service", "gelt-barbell-lifecycle.timer"):
            path = units / name
            raw = path.read_bytes()
            self.assertEqual(hashlib.sha256(raw).hexdigest(), h.UNITS[name])
            path.unlink()
            self.assertFalse(h.templates(units))
            path.write_bytes(raw + b"\n")
            self.assertFalse(h.templates(units))
            path.write_bytes(raw)
        self.assertTrue(h.templates(units))

    def test_cobalt_repin(self):
        name = "gelt-shadow-cobalt.service"
        raw = (UNITS / name).read_bytes()
        self.assertEqual(raw.count(b"GELT_COBALT_"), 8)
        for key, leaf in (("LEADERBOARD", "bench/barbell500-unified-trainval-leaderboard.json"),
                          ("OPTIONS_AUDIT", "options-audit/options.audit.json")):
            flag = f'"GELT_COBALT_{key}=%h/.local/state/gelt-shadow/{leaf}"'.encode()
            self.assertEqual(raw.count(flag), 1)
            for bad in (b"", flag + b" " + flag, flag.replace(b"%h/", b""), flag.replace(b"%h", b"/tmp"),
                        flag.replace(b"gelt-shadow/", b"gelt-shadow/../")):
                changed = raw.replace(flag, bad)
                (self.home / name).write_bytes(changed)
                self.assertFalse(h.pinned_unit(self.home, name, hashlib.sha256(changed).hexdigest()))

    def test_optional_cli_evidence(self):
        env = self.home / "env"
        env.touch(mode=0o600)

        def check(**expected):
            # Other clocks are deliberately absent. Inspect the actual CLI's
            # individual audit flag and the independent template exit code.
            for args in (["--all-clocks", self.root, "--env-file", env], ["--templates", UNITS]):
                result = subprocess.run([sys.executable, "-IS", h.__file__, *args], cwd=self.home,
                                        env={"HOME": str(self.home)}, capture_output=True)
                self.assertEqual(result.stderr, b"")
                self.assertNotIn(bytes(self.home), result.stdout)
                self.assertNotIn(b"private-canary", result.stdout)
                checks = json.loads(result.stdout)["checks"]
                if args[0] == "--templates":
                    self.assertEqual(result.returncode, int(False in expected.values()))
                    self.assertEqual(checks, {"templates": False not in expected.values()})
                else:
                    self.assertEqual(result.returncode, 1)
                    keys = ("options_audit", "options_observed_at", "options_ledger")
                    self.assertEqual({k: checks[k] for k in keys if k in checks}, expected)

        check()
        self.assertFalse(self.folder.exists())
        self.publish(self.clock)
        check(options_observed_at=True)
        self.publish(self.path)
        check(options_observed_at=True, options_audit=True, options_ledger=False)
        self.clock.chmod(0o640)
        check(options_observed_at=False, options_audit=True, options_ledger=False)
        self.clock.unlink()
        check(options_audit=True, options_ledger=False)
        self.assertEqual(self.path.read_bytes(), b"private-canary")

    def fixture(self):
        self.enterContext(patch.object(h.audit, "ledger_now", return_value=NOW))
        self.captures.mkdir(parents=True, mode=0o700)
        sessions, rows = [], []
        for day in (6, 7):
            date = f"2025-02-0{day}"
            at = date + "T19:45:01.123456789Z"
            long, short = "SPY250221C00100000", "SPY250221C00105000"
            data = encode(dict(utc_date=date, feed="indicative", quotes=[
                dict(symbol=long, bid="1.40", ask="1.50", timestamp=date + "T19:45:00Z"),
                dict(symbol=short, bid="1.00", ask="1.05", timestamp=date + "T19:45:00Z")]))
            digest = hashlib.sha256(data).hexdigest()
            self.publish(self.captures / (digest + ".json"), data)
            rows.append(f"{digest}.json={at}\n")
            event = dict(root="SPY", long=long, short=short, dte=21-day, action="OPEN" if day == 6 else "MARK",
                         long_price=1.5 if day == 6 else 1.4, short_price=1 if day == 6 else 1.05,
                         realized_usd=-1.31, unrealized_usd=-15, crossing_drag_usd=7.5 if day == 6 else 0)
            sessions.append(dict(at=at, snapshot_sha256=digest, events=[event]))
        tape = "".join(rows).encode()
        self.publish(self.clock, "".join(reversed(rows)).encode())
        self.publish(self.path)
        self.doc = dict(status="NOT_QUALIFIED", route="ROUTE_SHADOW_ONLY", tier3_locked=True,
                        options_live_unlock_usd="2500.00", live_allocated="0.00", feed="indicative",
                        reconciliation_status="RECONCILED", close_dte=2, fee_per_leg_contract=0.655,
                        initial_cash_usd=500, cash_usd=448.69, open_risk_usd=52.62, exit_reserve_usd=1.31,
                        fees_usd=1.31, realized_usd=-1.31, unrealized_usd=-15, equity_usd=483.69,
                        entry_debit_usd=50, crossing_drag_usd=7.5, crossing_drag_bps=1500, open_count=1,
                        closed_count=0, flattened_at_dte_2_count=0, unresolved_quote_holds=0,
                        skipped_roots=["IBIT", "QQQ"], input_sha256=hashlib.sha256(tape).hexdigest(),
                        sessions=sessions)
        self.raw = encode(self.doc) + b"\n"
        self.receipt(self.raw)
        self.assertTrue(self.valid())

    def receipt(self, raw):
        self.publish(self.ledger, raw)
        for path in (self.clock, self.path, self.ledger):
            os.utime(path, (NOW.timestamp(), NOW.timestamp()))

    def valid(self, excluded=None):
        return h.audit.check(self.root, h.publication_directory, excluded)["options_ledger"]

    def test_calibration_health(self):
        self.fixture()
        header = dict(tier3_locked=True, route="ROUTE_SHADOW_ONLY", qualification="NOT_QUALIFIED",
                      feed="indicative", disclaimer="Indicative != OPRA", close_dte=2,
                      contract_terms_status="UNVERIFIED_CONTRACT_TERMS", options_live_unlock_usd="2500.00")
        original = encode(dict(header, roots=dict(SPY={}, QQQ={}, IBIT={}), aggregate=dict(captures=2))) + b"\n"
        self.publish(self.path, original)
        self.receipt(self.raw)
        empty = dict(samples=0, rejected_zero_bid=0, rejected_wide_spread=0, median_spread_drag_bps=None,
                     p90_spread_drag_bps=None, min_underlying_move_usd=None, natural_debit_usd=None, natural_close_usd=None)
        spy = dict(empty, samples=4, median_spread_drag_bps="4000/7", p90_spread_drag_bps="2000/3",
                   min_underlying_move_usd=0.15, natural_debit_usd=0.5, natural_close_usd=0.35)
        companion = self.folder / "options.calibration.json"
        doc = dict(header, schema="gelt.options.calibration.v1", audit_sha256=hashlib.sha256(original).hexdigest(),
                   input_sha256=self.doc["input_sha256"], roots=dict(SPY=spy, QQQ=empty, IBIT=empty))

        def valid(raw, excluded=None):
            self.publish(companion, raw)
            return h.audit.check(self.root, h.publication_directory, excluded)["options_calibration"]

        raw = encode(doc) + b"\n"
        self.assertNotIn("options_calibration", h.audit.check(self.root, h.publication_directory))
        self.assertTrue(valid(raw))
        self.assertTrue(self.valid())
        # Friday remains due until Monday 21:15 UTC. Touching the file
        # cannot advance the authenticated observation session.
        with patch.object(h.audit, "ledger_now", return_value=NOW + timedelta(days=3, seconds=-1)):
            self.assertTrue(valid(raw))
        with patch.object(h.audit, "ledger_now", return_value=NOW + timedelta(days=3)):
            self.assertFalse(valid(raw))
        with patch.object(h.audit, "ledger_now", return_value=NOW - timedelta(days=1)):
            self.assertFalse(valid(raw))
        with patch.object(h.audit, "ledger_now", return_value=NOW.replace(hour=19, minute=45)):
            self.assertFalse(valid(raw))
        self.assertFalse(valid(raw, companion.stat()))
        for change in (dict(tier3_locked=1), dict(options_live_unlock_usd="500.00"), dict(feed="opra"),
                       dict(route="LIVE"), dict(audit_sha256="1"*64), dict(input_sha256="0"*64),
                       dict(roots={"SPY": spy}), dict(extra=True)):
            self.assertFalse(valid(encode(dict(doc, **change)) + b"\n"))
        for key, value in (("samples", -1), ("median_spread_drag_bps", -1), ("p90_spread_drag_bps", "-1/3"),
                           ("min_underlying_move_usd", -0.15), ("natural_close_usd", -0.35),
                           ("natural_debit_usd", -0.5), ("samples", 2),
                           ("median_spread_drag_bps", "8000/14"), ("p90_spread_drag_bps", 667),
                           ("min_underlying_move_usd", 0.14), ("natural_close_usd", "0.35"),
                           ("rejected_wide_spread", False), ("rejected_zero_bid", 1)):
            bad = dict(doc, roots=dict(doc["roots"], SPY=dict(spy, **{key: value})))
            self.assertFalse(valid(encode(bad) + b"\n"))
        for malformed in (b"{\n", b'{"roots":{},' + raw[1:], raw[:-1],
                          raw.replace(b'"samples":0', b'"samples":-0')):
            self.publish(companion, malformed)
            self.assertEqual(h.audit.check(self.root, h.publication_directory), dict(
                options_audit=True, options_observed_at=True, options_ledger=True, options_calibration=False))
        self.publish(self.path, original + b"\n")
        self.assertFalse(valid(raw))

    def test_calibration_quote_age(self):
        at = h.audit.stamp("2025-02-07T19:45:01.123456789Z")
        rows = {symbol: dict(bid="1", ask="1", timestamp="2025-02-07T19:30:01.123456789Z")
                for symbol in ("SPY250221C00100000", "SPY250221C00105000")}
        widths = {"SPY": []}
        stats = {"SPY": {"min_underlying_move_usd": None}}
        h.audit.calibrate_capture(rows, at, 2, stats, widths)
        self.assertEqual(widths["SPY"], [0, 0])
        for bad in ("2025-02-07T19:30:01.123456788Z", "2025-02-07T19:45:01.12345679Z",
                    "2025-02-06T19:45:01Z"):
            rows["SPY250221C00100000"]["timestamp"] = bad
            with self.subTest(bad=bad), self.assertRaises(ValueError):
                h.audit.calibrate_capture(rows, at, 2, stats, widths)

    def test_ledger_health(self):
        self.fixture()
        self.assertEqual(h.audit.CLOSED, h.CLOSED)
        before = self.ledger.stat()
        self.assertTrue(h.templates(UNITS))
        env = self.home / "env"
        env.touch(mode=0o600)
        self.assertTrue(h.all_clocks(self.root, env, 0)["checks"]["options_ledger"])
        self.assertEqual(self.ledger.read_bytes(), self.raw)
        self.assertEqual(self.ledger.stat().st_ctime_ns, before.st_ctime_ns)
        for protected in (self.clock, self.path, self.ledger, *self.captures.iterdir()):
            self.assertFalse(self.valid(protected.stat()))
        # Friday remains current until the Monday audit becomes due.
        with patch.object(h.audit, "ledger_now", return_value=NOW + timedelta(days=3, seconds=-1)):
            self.assertTrue(self.valid())
        with patch.object(h.audit, "ledger_now", return_value=NOW + timedelta(days=3)):
            self.assertFalse(self.valid())
        with patch.object(h.audit, "ledger_now", return_value=NOW + timedelta(days=6)):
            self.assertFalse(self.valid())
        for path in (self.path, self.clock):
            os.utime(path, (NOW.timestamp() + 1,) * 2)
            self.assertFalse(self.valid())
            self.receipt(self.raw)
        self.ledger.unlink()
        self.assertFalse(self.valid())
        self.assertFalse(h.templates(UNITS))

    def test_ledger_file_contract(self):
        self.fixture()
        for mode in (0o400, 0o640, 0o4600):
            self.ledger.chmod(mode)
            self.assertFalse(self.valid())
        self.ledger.chmod(0o600)
        other = self.home / "alias"
        os.link(self.ledger, other)
        self.assertFalse(self.valid())
        self.ledger.unlink()
        self.ledger.symlink_to(other)
        self.assertFalse(self.valid())
        self.ledger.unlink()
        os.mkfifo(self.ledger, 0o600)
        self.assertFalse(self.valid())
        self.ledger.unlink()
        self.ledger.mkdir()
        self.assertFalse(self.valid())

    def test_invalid_ledger(self):
        self.fixture()
        for bad in (b"", b"x" * (512 * 1024 + 1), b"{}\n", b"\xff\n", b"[[]]\n",
                    self.raw[:75], self.raw + b"{}\n", b'{"tier3_locked":true,' + self.raw[1:],
                    self.raw.replace(b"0.655", b"NaN"), self.raw.replace(b"1.31", b"1e999999999")):
            self.receipt(bad)
            self.assertFalse(self.valid())
        for key, value in [
                ("status", "QUALIFIED"), ("route", "LIVE"), ("tier3_locked", False), ("tier3_locked", 1),
                ("options_live_unlock_usd", "2500"), ("options_live_unlock_usd", "500.00"),
                ("live_allocated", "0.01"), ("live_allocated", 0), ("feed", "opra"),
                ("reconciliation_status", "UNRESOLVED_HOLD"), ("unresolved_quote_holds", 1),
                ("close_dte", 1), ("close_dte", True), ("close_dte", 45), ("mid_price_fills", 1),
                ("entry_debit_usd", 49), ("open_count", True), ("equity_usd", 500),
                ("fees_usd", 1.3), ("crossing_drag_bps", "1500/1"), ("cash_usd", "448.69"),
                ("skipped_roots", []), ("input_sha256", "0"*64), ("sessions", []),
                ("sessions", self.doc["sessions"][::-1])]:
            with self.subTest(key=key, value=value):
                self.receipt(encode({**self.doc, key: value}) + b"\n")
                self.assertFalse(self.valid())
        for key in self.doc:
            self.receipt(encode({k: v for k, v in self.doc.items() if k != key}) + b"\n")
            self.assertFalse(self.valid(), key)

    def test_ledger_events(self):
        self.fixture()
        for key, value in [("action", "CLOSE"), ("long_price", 1.45), ("short_price", 1.025),
                           ("long", "SPY250221P00100000"), ("mid_price_fill", True), ("dte", 1),
                           ("unrealized_usd", None), ("realized_usd", 0), ("root", "QQQ"),
                           ("crossing_drag_usd", 0), ("reason", "missing")]:
            doc = json.loads(self.raw)
            doc["sessions"][0]["events"][0][key] = value
            self.receipt(encode(doc) + b"\n")
            self.assertFalse(self.valid(), key)
        for key, value in [("events", []), ("at", self.doc["sessions"][0]["at"]),
                           ("snapshot_sha256", "a"*64), ("unexpected", 1)]:
            doc = json.loads(self.raw)
            doc["sessions"][1][key] = value
            self.receipt(encode(doc) + b"\n")
            self.assertFalse(self.valid(), key)

    def test_latest_observation_and_integrity(self):
        self.fixture()
        original = self.clock.read_bytes()
        early = b"a"*64 + b".json=2025-02-07T19:45:01.123456788Z\n"
        self.publish(self.clock, original + early)
        self.receipt(self.raw)
        self.assertTrue(self.valid())
        for bad in (early.replace(b"788Z", b"789Z"), early.replace(b"788Z", b"791Z"),
                    early.replace(b"788Z", b"790Z"), original, b"x\n"):
            self.publish(self.clock, original + bad)
            self.receipt(self.raw)
            self.assertFalse(self.valid())
        self.publish(self.clock, original)
        self.receipt(self.raw)
        capture = next(self.captures.iterdir())
        capture.write_bytes(capture.read_bytes().replace(b"1.40", b"1.41"))
        self.assertFalse(self.valid())

    def test_changed_during_read(self):
        self.fixture()
        read = h.audit.private_bytes

        def changed(fd, name, info):
            raw = read(fd, name, info)
            if name == self.ledger.name:
                self.ledger.rename(self.home / "prior")
                self.receipt(raw)
            return raw

        with patch.object(h.audit, "private_bytes", changed):
            self.assertFalse(self.valid())

    def test_lifecycle_publication(self):
        from ops.fleet.test_barbell_healthcheck import NOW, NAMES, receipt, write

        tick = NOW.replace(minute=25)
        self.assertEqual(h.lifecycle_check(self.root, tick), {})
        directory = self.root / "barbell-lifecycle"
        path = directory / "barbell.lifecycle.json"
        directory.mkdir(mode=0o700, parents=True)
        self.assertEqual(h.lifecycle_check(self.root, tick), {})
        forward = self.root / "barbell-forward"
        forward.mkdir(mode=0o700)
        lock = dict(tier3_locked=True, qualification="NOT_QUALIFIED", route="ROUTE_SHADOW_ONLY")
        books = []
        for inverse, name in enumerate(NAMES):
            doc = receipt(inverse)
            raw = encode(doc)
            write(forward / name, raw)
            books.append(dict(lock, mode=doc["mode"], verified=True, receipt_sha256=hashlib.sha256(raw).hexdigest(),
                              state="SHADOW", action="OBSERVE", transitions=[]))
        report = dict(lock, schema="gelt.barbell.lifecycle.v1", as_of=doc["as_of"], books=books,
                      etf_tape_sha256=doc["etf_tape_sha256"], crypto_tape_sha256=doc["crypto_tape_sha256"])
        valid = encode(report) + b"\n"

        def check(ok):
            self.assertEqual(h.lifecycle_check(self.root, tick), {"barbell_lifecycle": ok})

        write(path, valid.ljust(65536))
        check(True)
        with patch.object(h, "bounded", side_effect=AssertionError("opened environment file")):
            self.assertEqual(h.lifecycle_check(self.root, tick, path.stat()), {"barbell_lifecycle": False})
        for raw in (b"", b"[]", b"\xff", valid.ljust(65537), b'{"tier3_locked":false,' + valid[1:]):
            write(path, raw)
            check(False)
        for change in (dict(schema="other"), dict(as_of="2025-07-02T00:00:00Z"),
                       dict(as_of="2025-07-04T00:00:00Z"), dict(tier3_locked=1),
                       dict(route="other"), dict(qualification="other"), dict(crypto_tape_sha256="a"*64),
                       dict(etf_tape_sha256="a"*64), dict(books=books[::-1]), dict(books=books[:1])):
            with self.subTest(change=change):
                write(path, encode(dict(report, **change)))
                check(False)
        for change in (dict(verified=1), dict(tier3_locked=False), dict(route="other"),
                       dict(action="other"), dict(state="DEMOTED"), dict(transitions=None),
                       dict(receipt_sha256="a"*64), dict(mode="fixed")):
            write(path, encode(dict(report, books=[books[0], dict(books[1], **change)])))
            check(False)
        write(path, valid)
        path.chmod(0o640)
        check(False)
        path.chmod(0o600)
        directory.chmod(0o750)
        check(False)
        directory.chmod(0o700)
        with patch("os.geteuid", return_value=os.geteuid()+1):
            check(False)
        check(True)
        alias = self.home / "alias"
        os.link(path, alias)
        check(False)
        path.unlink()
        path.symlink_to(alias)
        check(False)
        path.unlink()
        os.mkfifo(path, 0o600)
        check(False)
        path.unlink()
        directory.rmdir()
        directory.symlink_to(self.home)
        check(False)

    def test_metadata_and_env_exclusion(self):
        for key, path, limit in (("options_observed_at", self.clock, 32768),
                                 ("options_audit", self.path, 65536)):
            with self.subTest(key=key):
                self.publish(path, b"x" * limit)
                expected = {} if path == self.clock else {"options_ledger": False}
                self.assertEqual(h.templates(UNITS), path == self.clock)
                with patch("builtins.open", side_effect=AssertionError("opened private file")):
                    self.assertEqual(h.audit.check(self.root, h.publication_directory), {key: True, **expected})
                    self.assertEqual(h.audit.check(self.root, h.publication_directory, path.stat()), {key: False, **expected})
                for raw in (b"", b"x" * (limit + 1)):
                    self.publish(path, raw)
                    self.assertFalse(h.templates(UNITS))
                self.publish(path)
                path.chmod(0o640)
                self.assertFalse(h.templates(UNITS))
                path.chmod(0o600)
                other = self.home / path.name
                os.link(path, other)
                self.assertFalse(h.templates(UNITS))
                path.unlink()
                path.symlink_to(other)
                self.assertFalse(h.templates(UNITS))
                path.unlink()
                os.mkfifo(path, 0o600)
                self.assertFalse(h.templates(UNITS))
                path.unlink()
        self.folder.chmod(0o750)
        self.assertFalse(h.templates(UNITS))
        self.folder.rmdir()
        self.folder.symlink_to(self.home)
        self.assertFalse(h.templates(UNITS))


def compiled_audit(binary):
    """Run the exact offline command against two synthetic intraday captures."""
    with tempfile.TemporaryDirectory() as tmp:
        home = Path(tmp) / "audit home"
        svc = config(SERVICE)["Service"]
        root = Path(svc["WorkingDirectory"].replace("%h", str(home)))
        args = shlex.split(svc["ExecStart"])
        if args != COMMAND:
            raise AssertionError("unexpected audit command")
        args = [arg.replace("%h", str(home)) for arg in args]
        captures, clock, target = map(Path, args[-5::2])
        captures.mkdir(mode=0o700, parents=True)
        target.parent.mkdir(mode=0o700)
        shutil.copy(binary, root / "gelt-shadow-fleet")

        def capture(at, bid="5.99", date="2025-02-06"):
            quotes = [dict(symbol=s, bid=bid, ask="6.00", timestamp=date + "T" + at)
                      for s in ("SPY250221C00100000", "SPY250221C00105000")]
            raw = encode(dict(utc_date=date, feed="indicative", quotes=quotes))
            path = captures / (hashlib.sha256(raw).hexdigest() + ".json")
            path.write_bytes(raw)
            path.chmod(0o600)
            return path

        first = capture("15:00:00Z")
        second = capture("19:45:00Z", "5.98")
        row = first.name + "=2025-02-06T15:00:01Z\n"
        other = second.name + "=2025-02-06T19:45:01.123456789Z\n"
        clock.write_text(row + other)
        clock.chmod(0o600)
        result = subprocess.run(args, cwd=root, capture_output=True, check=True)
        report = json.loads(result.stdout)
        if (target.read_bytes() != result.stdout or report["aggregate"]["captures"] != 2
                or report["aggregate"]["rejected_stale"] != 0 or not report["tier3_locked"]
                or report["route"] != "ROUTE_SHADOW_ONLY" or report["qualification"] != "NOT_QUALIFIED"):
            raise AssertionError("invalid compiled publication")
        companion = target.with_name("options.calibration.json")
        calibrated = subprocess.run(args[:-2] + ["-calibration-out", str(companion)], cwd=root,
                                    capture_output=True, check=True)
        with patch.object(Path, "home", return_value=home), patch.object(
                h.audit, "ledger_now", return_value=NOW - timedelta(days=1)):
            checks = h.audit.check(root, h.publication_directory)
        if (not checks["options_calibration"] or companion.read_bytes() != calibrated.stdout
                or target.read_bytes() != result.stdout):
            raise AssertionError("calibration diverged from canonical audit")
        companion.unlink()
        for bad in (row, row + other + row, row + other + "x", "x" * 32769, None):
            if bad is None:
                clock.unlink()
            else:
                clock.write_text(bad)
            failed = subprocess.run(args, cwd=root, capture_output=True)
            if not failed.returncode or failed.stdout or target.read_bytes() != result.stdout:
                raise AssertionError("failed audit changed publication")

        post = shlex.split(svc["ExecStartPost"])
        if post != LEDGER:
            raise AssertionError("unexpected ledger command")
        post = [arg.replace("%h", str(home)) for arg in post]
        ledger = Path(post[-1])
        mapping = row + other
        for count, d in enumerate((7, 10, 11, 12, 13, 14, 18, 19, 20), 2):
            day = f"2025-02-{d:02d}"
            if count == 2:
                morning = capture("15:00:00Z", date=day)
                mapping += morning.name + "=" + day + "T15:00:01Z\n"
                clock.write_text(mapping)
                clock.chmod(0o600)
                subprocess.run(args, cwd=root, capture_output=True, check=True)
                subprocess.run(post, cwd=root, capture_output=True, check=True)
            latest = capture("19:45:00Z", date=day)
            mapping += latest.name + "=" + day + "T19:45:01Z\n"
            clock.write_text(mapping)
            clock.chmod(0o600)
            subprocess.run(args, cwd=root, capture_output=True, check=True)
            published = subprocess.run(post, cwd=root, capture_output=True, check=True).stdout
            doc = json.loads(published)
            if (ledger.read_bytes() != published or ledger.stat().st_mode & 0o7777 != 0o600
                    or len(doc["sessions"]) != count or doc["sessions"][0]["snapshot_sha256"] != second.stem
                    or doc["sessions"][-1]["snapshot_sha256"] != latest.stem):
                raise AssertionError("wrong daily publication")
            now = datetime.fromisoformat(day + "T21:15:00+00:00")
            for path in (clock, target, ledger):
                os.utime(path, (now.timestamp(), now.timestamp()))
            with patch.object(Path, "home", return_value=home), patch.object(h.audit, "ledger_now", return_value=now):
                if not h.audit.check(root, h.publication_directory)["options_ledger"]:
                    raise AssertionError("compiled ledger failed offline health check")
        if doc["closed_count"] != 1 or doc["flattened_at_dte_2_count"] != 1:
            raise AssertionError("expected a two-DTE exit")
        latest.unlink()
        clock.write_text(mapping.rsplit(latest.name, 1)[0])
        failed = subprocess.run(post, cwd=root, capture_output=True)
        if not failed.returncode or failed.stdout or ledger.read_bytes() != published:
            raise AssertionError("rolled ledger back to a shorter tape")
        capture("19:45:00Z", date=day)
        clock.write_text(mapping)
        corrupt = published.replace(b'"tier3_locked":true', b'"tier3_locked":false')
        ledger.write_bytes(corrupt)
        failed = subprocess.run(post, cwd=root, capture_output=True)
        if not failed.returncode or failed.stdout or ledger.read_bytes() != corrupt:
            raise AssertionError("replaced a tampered prior ledger")


if __name__ == "__main__":
    compiled_audit(Path(sys.argv[1]).resolve())
