"""In-process health CLI tests using only temporary exports and fake indicators."""
from contextlib import redirect_stderr, redirect_stdout
from datetime import datetime, timezone
import hashlib
import io
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
from types import SimpleNamespace
import unittest
from unittest.mock import MagicMock, patch

from ops.fleet import healthcheck


BAR = "2024-02-29T00:00:00Z"


def export():
    leg = dict(Initial="10", Cash="9", Qty="1/2", Basis="1", Realized="0",
               Unrealized="1/2", Mark="3")
    book = dict(strategy_id="fixture", mode="live-forward", Freshness="current",
                bar_ts=BAR, Bars=1, Legs=[leg], Initial="10", Equity="21/2", Peak="11")
    return dict(Schema="gelt.shadowfleet.forward.v1", mode="live-forward",
                expected_bar_ts=BAR, Fleet=[book])


class HealthEdges(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        root = Path(tmp.name).resolve()
        self.state = root / "state.json"
        self.pid = root / "fixture.pid"
        self.pid.write_text("123\n", encoding="ascii")
        self.state.write_text(json.dumps(export()), encoding="utf-8")

    def check(self, code, *options):
        # Route the probe's process lookup entirely to an in-memory object.
        proc = MagicMock()
        proc.__truediv__.return_value.__truediv__.return_value.read_text.return_value = "123 (fixture) S"

        def synthetic_path(name):
            if name == "/proc":
                return proc
            self.assertIn(name, (str(self.pid), str(self.state)))
            return Path(name)

        args = ["healthcheck", "--export", str(self.state), "--pid-file", str(self.pid),
                "--min-free-bytes", "100", *options]
        output = io.StringIO()
        with patch.object(sys, "argv", args), patch.object(healthcheck, "Path", synthetic_path), \
                patch.object(healthcheck, "datetime") as clock, \
                patch.object(healthcheck.shutil, "disk_usage", return_value=SimpleNamespace(free=100)), \
                redirect_stdout(output):
            clock.now.return_value = datetime(2024, 3, 1, tzinfo=timezone.utc)
            self.assertEqual(healthcheck.main(), code)
        result = json.loads(output.getvalue())
        self.assertIs(result["healthy"], code == 0)
        return result

    def test_healthy_at_disk_threshold(self):
        result = self.check(0)
        self.assertEqual(result["expected_bar_ts"], BAR)
        self.assertEqual(result["checks"], dict(feed_fresh=True, books_conserved=True,
                                                disk_ok=True, pid_alive=True))
        self.assertFalse(self.check(1, "--min-free-bytes", "101")["checks"]["disk_ok"])

    def test_missing_export(self):
        self.state.unlink()
        self.assertEqual(self.check(1)["checks"], dict(feed_fresh=False, books_conserved=False,
                                                      disk_ok=True, pid_alive=True))
        self.assertFalse(self.state.exists())

    def test_corrupt_state_and_malformed_json(self):
        valid = self.state.read_bytes()
        duplicate = b'{"Fleet":[],' + valid[1:]
        for raw in (b'\xff', b'{"Fleet":', b'[]', b'{}', duplicate):
            with self.subTest(raw=raw):
                self.state.write_bytes(raw)
                self.assertEqual(self.check(1)["checks"], dict(feed_fresh=False, books_conserved=False,
                                                              disk_ok=True, pid_alive=True))
                self.assertEqual(self.state.read_bytes(), raw)

    def test_stale_export_or_book(self):
        for field in ("expected_bar_ts", "bar_ts"):
            data = export()
            target = data if field == "expected_bar_ts" else data["Fleet"][0]
            target[field] = "2024-02-28T00:00:00Z"
            self.state.write_text(json.dumps(data), encoding="utf-8")
            with self.subTest(field=field):
                checks = self.check(1)["checks"]
                self.assertFalse(checks["feed_fresh"])
                self.assertTrue(checks["books_conserved"])

    def test_missing_pid_file(self):
        self.pid.unlink()
        self.assertFalse(self.check(1)["checks"]["pid_alive"])

    def test_invalid_threshold_is_usage_error(self):
        with redirect_stderr(io.StringIO()), self.assertRaises(SystemExit) as error:
            self.check(2, "--min-free-bytes", "-1")
        self.assertEqual(error.exception.code, 2)


class ShadowChecks(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name).resolve()
        self.forward = self.root / "state/forward"
        self.close = datetime(2024, 3, 1, tzinfo=timezone.utc)
        self.folder = self.forward / f"close-{int(self.close.timestamp())}"
        self.folder.mkdir(parents=True)
        self.link = self.forward / "current"
        self.link.symlink_to(self.folder.name)
        book = export()["Fleet"][0]
        book.update(mode="replay", Drawdown="0")
        book["Legs"][0].update(Symbol="ETH/USD", Regime="synthetic")
        self.data = dict(Schema="gelt.synthetic.replay.v1", Source={"Mode": "replay"}, Fleet=[book])
        stamp = "2024-03-01T00:00:00Z"
        receipt = dict(ts_utc=stamp, strategy_id="fixture", from_stage="shadow_active",
                       to_stage="shadow_active")
        self.snap = dict(schema="gelt.lifecycle.snapshot.v1", tier3_locked=True, mode="replay",
                         generated_at=stamp, stages={"fixture": "shadow_active"},
                         allocations={}, cash_reserve=1, recent_receipts=[receipt])
        self.routes = dict(schema="gelt.simulated.routes.v1", tier3_locked=True,
                           owner_btc_floor="FLOOR", inventory={"BTC": "FLOOR"},
                           sleeves={"fixture": {"route": "ROUTE_SHADOW_ONLY"}})
        self.publish()

    def publish(self):
        for name, data in (("fleet.export", self.data), ("snapshot", self.snap), ("routes", self.routes)):
            (self.folder / (name + ".json")).write_text(json.dumps(data).replace('"FLOOR"', "0.000207247"))

    def check(self, healthy):
        output = io.StringIO()
        args = ["healthcheck", "--shadow-root", str(self.root), "--min-free-bytes", "0"]
        with patch.object(sys, "argv", args), patch.object(healthcheck, "datetime") as clock, redirect_stdout(output):
            clock.now.return_value = self.close
            self.assertEqual(healthcheck.main(), int(not healthy))
        self.assertIs(json.loads(output.getvalue())["healthy"], healthy)

    def test_daily_projection(self):
        self.check(True)
        book = self.data["Fleet"][0]
        for obj, key, bad in (
                (book, "mode", "live-forward"), (book, "Freshness", "halted"),
                (book, "bar_ts", "2024-02-28T00:00:00Z"), (book, "Equity", "12"),
                (book, "Bars", True), (self.snap, "tier3_locked", 1),
                (self.snap, "stages", {"fixture": "paper_allocated"}),
                (self.snap, "generated_at", BAR), (self.snap, "recent_receipts", []),
                (self.snap, "allocations", {"fixture": 1}), (self.routes, "tier3_locked", False),
                (self.routes, "inventory", {"BTC": 0}), (self.routes, "inventory", {"BTC": True}),
                (self.routes, "owner_btc_floor", "0.000207247"),
                (self.routes, "sleeves", {"fixture": {"route": "OTHER"}})):
            with self.subTest(key=key):
                old, obj[key] = obj[key], bad
                self.publish()
                self.check(False)
                obj[key] = old
        self.routes["mock_paper"] = {}
        self.publish()
        self.check(False)

    def test_bad_generation_and_inputs(self):
        self.link.unlink()
        self.check(False)
        self.link.symlink_to(self.folder)
        self.check(False)
        self.link.unlink()
        self.link.symlink_to(self.folder.name)
        path = self.folder / "snapshot.json"
        for raw in (b'{"x":1,"x":2}', b'{"x":NaN}', b'[]', b'\xff'):
            path.write_bytes(raw)
            self.check(False)
        self.publish()
        other = self.root / "other"
        path.rename(other)
        path.symlink_to(other)
        self.check(False)

    def test_cobalt_template_opt_in(self):
        import shutil
        units = self.root / "units"
        shutil.copytree(Path(__file__).with_name("systemd"), units)
        unit = units / "gelt-shadow-cobalt.service"
        original = unit.read_text()
        setting = "GELT_COBALT_ETF_FORWARD=%h/.local/state/gelt-shadow/etf-forward/etf.forward.json"
        options = "GELT_COBALT_OPTIONS_DIR=%h/.local/state/gelt-shadow/options-snapshots"
        low = "GELT_COBALT_ETF_LOWVOL=%h/.local/state/gelt-shadow/etf-forward/etf.lowvol.forward.json"
        bench = "GELT_COBALT_BENCH_SUMMARY=%h/.local/state/gelt-shadow/bench/cobalt.bench.json"
        self.assertIn(f'ExecStart=/usr/bin/env -i "{setting}" "{options}" "{low}" "{bench}" '
                      '"GELT_COBALT_BARBELL_FORWARD=%h/.local/state/gelt-shadow/barbell-forward/barbell.forward.json" '
                      '"GELT_COBALT_BARBELL_INVVOL=%h/.local/state/gelt-shadow/barbell-forward/barbell.invvol.forward.json" '
                      '"GELT_COBALT_LEADERBOARD=%h/.local/state/gelt-shadow/bench/barbell500-unified-trainval-leaderboard.json" '
                      '"GELT_COBALT_OPTIONS_AUDIT=%h/.local/state/gelt-shadow/options-audit/options.audit.json" '
                      './gelt-shadow-fleet ', original)
        self.assertEqual(original.count("GELT_COBALT_OPTIONS_DIR="), 1)
        self.enterContext(patch.object(Path, "home", return_value=self.root))
        for bad in ("", "GELT_COBALT_ETF_FORWARD=etf.forward.json",
                    "GELT_COBALT_ETF_FORWARD=/tmp/other.json", setting + "/../other.json"):
            unit.write_text(original.replace(setting, bad))
            self.assertFalse(healthcheck.templates(units))
        for bad in ("", "GELT_COBALT_OPTIONS_DIR=options-snapshots",
                    "GELT_COBALT_OPTIONS_DIR=/tmp/options-snapshots",
                    options + "/../other", options + '-copy', options + '" "' + options):
            with self.subTest(setting=bad):
                unit.write_text(original.replace(options, bad))
                self.assertFalse(healthcheck.templates(units))
        for flag in (low, bench):
            key, path = flag.split("=")
            self.assertEqual(original.count(key + "="), 1)
            for bad in ("", key + "=relative", key + "=/tmp/other", key + "=" + path + "/../other",
                        flag + '" "' + flag, flag + ".bak"):
                with self.subTest(setting=bad):
                    unit.write_text(original.replace(flag, bad))
                    self.assertFalse(healthcheck.templates(units))
                    # A future accidental re-pin alone must not allow a different opt-in.
                    changed = hashlib.sha256(unit.read_bytes()).hexdigest()
                    with patch.dict(healthcheck.UNITS, {unit.name: changed}):
                        self.assertFalse(healthcheck.templates(units))
        unit.write_text(original)
        report = self.root / ".local/state/gelt-shadow/etf-forward/etf.forward.json"
        report.parent.mkdir(parents=True)
        report.touch()
        self.assertTrue(healthcheck.templates(units))
        report.unlink()
        report.symlink_to(self.root / "missing")
        self.assertFalse(healthcheck.templates(units))
        report.unlink()
        report.parent.rmdir()
        report.parent.symlink_to(self.root, target_is_directory=True)
        self.assertFalse(healthcheck.templates(units))
        with patch.object(Path, "home", return_value=Path("relative")):
            self.assertFalse(healthcheck.templates(units))

    def test_optional_lowvol_template_metadata(self):
        self.enterContext(patch.object(Path, "home", return_value=self.root))
        units = Path(__file__).with_name("systemd")
        folder = self.root / ".local/state/gelt-shadow/etf-forward"
        folder.mkdir(mode=0o700, parents=True)
        path = folder / "etf.lowvol.forward.json"
        self.assertTrue(healthcheck.templates(units))
        path.symlink_to(folder / "missing")
        self.assertFalse(healthcheck.templates(units))
        path.unlink()
        path.touch(mode=0o600)
        self.assertTrue(healthcheck.templates(units))
        path.chmod(0o644)
        self.assertFalse(healthcheck.templates(units))
        path.chmod(0o600)
        os.link(path, folder / "alias")
        self.assertFalse(healthcheck.templates(units))

    def test_options_template_metadata_only(self):
        units = Path(__file__).with_name("systemd")
        self.enterContext(patch.object(Path, "home", return_value=self.root))
        folder = self.root / ".local/state/gelt-shadow/options-snapshots"
        self.assertTrue(healthcheck.templates(units))
        self.assertFalse(folder.exists())
        folder.mkdir(mode=0o700, parents=True)
        # An unrelated malformed entry is irrelevant to template preflight.
        (folder / "unpublished").touch()
        scan = os.scandir

        def units_only(path):
            self.assertEqual(Path(path), units)
            return scan(path)

        with patch("os.scandir", side_effect=units_only):
            self.assertTrue(healthcheck.templates(units))
        for mode in (0o755, 0o770, 0o500, 0o1700, 0o2700):
            with self.subTest(mode=oct(mode)):
                folder.chmod(mode)
                self.assertFalse(healthcheck.templates(units))
        folder.chmod(0o700)
        real = folder.rename(folder.with_name("private"))
        folder.symlink_to(real, target_is_directory=True)
        self.assertFalse(healthcheck.templates(units))
        folder.unlink()
        folder.symlink_to(self.root / "absent")
        self.assertFalse(healthcheck.templates(units))
        folder.unlink()
        folder.touch(mode=0o700)
        self.assertFalse(healthcheck.templates(units))
        folder.unlink()
        self.assertTrue(healthcheck.templates(units))
        with patch.object(Path, "home", return_value=self.root / ".." / self.root.name):
            self.assertFalse(healthcheck.templates(units))

    def test_exact_templates(self):
        import shutil
        self.enterContext(patch.object(Path, "home", return_value=self.root))
        units = self.root / "units"
        shutil.copytree(Path(__file__).with_name("systemd"), units)
        self.assertTrue(healthcheck.templates(units))
        extra = units / "unexpected.timer"
        extra.write_bytes((units / "gelt-options-snapshot.timer").read_bytes())
        self.assertFalse(healthcheck.templates(units))
        extra.unlink()
        for suffix in ("service", "timer"):
            path = units / ("gelt-options-snapshot." + suffix)
            raw = path.read_bytes()
            path.unlink()
            self.assertFalse(healthcheck.templates(units))
            path.write_bytes(raw)
        self.assertTrue(healthcheck.templates(units))
        for unit in units.iterdir():
            raw = unit.read_bytes()
            if unit.suffix == ".service":
                self.assertIn(b"WorkingDirectory=%h/.local/state/gelt-shadow\n", raw)
                for bad in (b"ProtectHome=yes", b"ProtectHome=read-only", b"PrivateDevices=yes",
                            b"CapabilityBoundingSet=", b"ReadWritePaths=/tmp"):
                    unit.write_bytes(raw + bad + b"\n")
                    self.assertFalse(healthcheck.templates(units))
            unit.write_bytes(raw + b"\n[Service]\nExecStartPre=/bin/false\n")
            self.assertFalse(healthcheck.templates(units))
            unit.write_bytes(raw)
        forward = units / "gelt-shadow-forward.service"
        forward.write_bytes(forward.read_bytes().replace(b"-spine", b"-spine -paper"))
        self.assertFalse(healthcheck.templates(units))
        forward.unlink()
        self.assertFalse(healthcheck.templates(units))


    def clocks(self):
        self.env = self.root / ".config/gelt-shadow/marketdata.env"
        self.env.parent.mkdir(mode=0o700, parents=True)
        self.env.touch(mode=0o600)
        self.options = self.root / "options-snapshots"
        self.options.mkdir(mode=0o700)
        self.snapshot = self.record(b'{"feed":"indicative","utc_date":"2024-02-29"}')
        self.etf = self.root / "etf-forward/etf.forward.json"
        self.etf.parent.mkdir()
        self.ledger = dict(schema="gelt.etf.forward.v1", tier3_locked=True,
                           route="ROUTE_SHADOW_ONLY", calendar="NYSE-2025-2027-v1",
                           tape_sha256="a"*64, as_of="2024-02-29T22:05:01.123456789Z", books=[])
        for cap in (225, 450):
            for fee in (5, 10, 15):
                decision = dict(held="GLD", target="GLD", cash=0, shares=cap, fees=0,
                                sold_notional=0, bought_notional=0)
                self.ledger["books"].append(dict(held="GLD", target="GLD", sleeve=cap,
                                                 bps=fee, latest_decision=decision,
                                                 equity=cap, spy_equity=cap))
        self.etf.write_text(json.dumps(self.ledger))

    def record(self, raw):
        path = self.options / (hashlib.sha256(raw).hexdigest()+".json")
        path.write_bytes(raw)
        return path

    def combined(self, healthy, env=None, *, companion=None, bench=None):
        output = io.StringIO()
        args = ["healthcheck", "--all-clocks", str(self.root), "--min-free-bytes", "0"]
        if env:
            args += ["--env-file", str(env)]
        with patch.object(sys, "argv", args), patch.object(healthcheck, "datetime") as clock, \
                patch.object(Path, "home", return_value=self.root), redirect_stdout(output):
            clock.now.return_value = self.close
            self.assertEqual(healthcheck.main(), int(not healthy), output.getvalue())
        result = json.loads(output.getvalue())
        self.assertIs(result["healthy"], healthy)
        expected = {"disk_ok", "books_conserved", "cobalt_inputs", "shadow_only",
                    "etf_forward", "options_snapshots", "env_permissions"}
        if bench is not None:
            expected.add("cobalt_bench")
            self.assertIs(result["checks"]["cobalt_bench"], bench)
        if companion is not None:
            expected.add("etf_lowvol")
            self.assertIs(result["checks"]["etf_lowvol"], companion)
        self.assertEqual(set(result["checks"]), expected)
        self.assertNotIn(str(self.root), output.getvalue())
        return result

    def paired_clocks(self):
        self.clocks()
        self.etf.parent.chmod(0o700)
        self.etf.chmod(0o600)
        for book in self.ledger["books"]:
            book["latest_decision"].update(signal_session="2024-02-27T05:00:00Z",
                                           execution_session="2024-02-28T05:00:00Z")
        self.etf.write_text(json.dumps(self.ledger))
        self.lowvol = self.etf.with_name("etf.lowvol.forward.json")
        self.lowvol.touch(mode=0o600)
        data = json.loads(self.etf.read_text())
        data.update(schema="gelt.etf.lowvol.forward.v1", strategy="macro6_lowvol_60",
                    status="NOT_QUALIFIED")
        self.lowvol.write_text(json.dumps(data))
        return data

    def test_bench_is_independent_of_paired_clocks(self):
        self.paired_clocks()
        baseline = self.combined(True, companion=True)
        summary = self.root / "bench/cobalt.bench.json"
        summary.parent.mkdir(mode=0o700)
        summary.parent.chmod(0o755)
        self.assertEqual(self.combined(True, companion=True), baseline)
        summary.touch(mode=0o600)
        summary.write_bytes(bench_fixture())
        self.combined(False, companion=True, bench=False)
        summary.parent.chmod(0o700)
        for valid, raw in ((True, bench_fixture()), (False, b"{}"), (True, bench_fixture())):
            summary.write_bytes(raw)
            result = self.combined(valid, companion=True, bench=valid)
            del result["checks"]["cobalt_bench"]
            self.assertEqual(result["checks"], baseline["checks"])
            self.assertEqual(result["etf_lowvol_status"], baseline["etf_lowvol_status"])
            self.assertEqual(result["etf_status"], baseline["etf_status"])
        summary.chmod(0o644)
        self.combined(False, companion=True, bench=False)
        summary.unlink()
        self.assertEqual(self.combined(True, companion=True), baseline)

    def test_bench_excludes_supplied_env_before_open(self):
        self.clocks()
        summary = self.root / "bench/cobalt.bench.json"
        summary.parent.mkdir(mode=0o700)
        summary.touch(mode=0o600)
        original = os.open

        def guarded(path, *args, **kwargs):
            self.assertNotEqual(Path(path).name, summary.name)
            return original(path, *args, **kwargs)

        with patch("os.open", side_effect=guarded):
            result = self.combined(False, summary, bench=False)
            self.assertTrue(result["checks"]["env_permissions"])

    def test_companion_status(self):
        data = self.paired_clocks()
        before = self.lowvol.stat().st_mtime_ns
        good = self.combined(True, companion=True)
        self.assertEqual(good["etf_lowvol_status"], "current")
        self.assertTrue(healthcheck.etf_forward(self.etf))
        self.assertEqual(self.lowvol.stat().st_mtime_ns, before)
        # A different target from the primary is valid. Exact recurring
        # marks must agree within the strategy across both sleeve sizes.
        for book in data["books"]:
            book["held"] = book["target"] = "XLE"
            book["latest_decision"].update(held="XLE", target="XLE")
            book["equity"] = str(healthcheck.Fraction(book["sleeve"] * 8, 7))
        self.lowvol.write_text(json.dumps(data))
        self.combined(True, companion=True)
        self.ledger["as_of"] = data["as_of"] = "2024-02-29T22:04:59Z"
        self.etf.write_text(json.dumps(self.ledger))
        self.lowvol.write_text(json.dumps(data))
        stale = self.combined(False, companion=True)
        self.assertEqual(stale["etf_lowvol_status"], "stale")
        self.assertTrue(stale["checks"]["etf_lowvol"])
        self.lowvol.unlink()
        self.assertTrue(healthcheck.etf_forward(self.etf))
        self.assertEqual(self.combined(False)["etf_lowvol_status"], "unavailable")

    def test_companion_rejections_preserve_primary(self):
        data = self.paired_clocks()
        book = data["books"][-1]
        d = book["latest_decision"]
        for obj, key, value in (
                (data, "status", "QUALIFIED"), (data, "strategy", "private-sentinel"),
                (data, "schema", "gelt.etf.forward.v1"), (data, "tier3_locked", 1),
                (data, "route", "ROUTE_PAPER"), (data, "tape_sha256", "b"*64),
                (data, "calendar", "unknown"), (data, "as_of", "2024-02-29T22:05:01Z"),
                (data, "books", data["books"][:5]), (book, "bps", 5),
                (book, "equity", "3151/7"), (book, "spy_equity", 451),
                (d, "cash", -1), (d, "shares", 0), (d, "fees", 1),
                (d, "bought_notional", -1), (d, "sold_notional", 1),
                (d, "execution_session", "2024-02-27T02:00:00Z"),
                (d, "signal_session", "2024-02-26T05:00:00Z")):
            with self.subTest(field=key, value=value):
                old, obj[key] = obj[key], value
                self.lowvol.write_text(json.dumps(data))
                self.assertFalse(healthcheck.etf_forward(self.etf))
                got = self.combined(False, companion=False)
                self.assertEqual(got["etf_lowvol_status"], "unavailable")
                self.assertEqual(got["etf_status"], "current")
                self.assertTrue(all(v for k, v in got["checks"].items() if k != "etf_lowvol"))
                self.assertNotIn("private-sentinel", json.dumps(got))
                obj[key] = old

    def test_companion_conservation(self):
        data = self.paired_clocks()
        # A different but internally uniform GLD mark cannot match the tape.
        for book in data["books"]:
            book["equity"] *= 2
        self.lowvol.write_text(json.dumps(data))
        self.combined(False, companion=False)
        for book in data["books"]:
            book["equity"] //= 2
        d = data["books"][0]["latest_decision"]
        for change in (dict(bought_notional=225, fees="9/80"),
                       dict(bought_notional=90, fees="9/200"),
                       dict(sold_notional=2000, fees=1)):
            old = d.copy()
            d.update(change)
            raw = json.dumps(data).replace('"9/80"', "0.1125").replace('"9/200"', "0.045")
            self.lowvol.write_text(raw)
            self.combined(False, companion=False)
            d.update(old)
        # A one-unit difference in the eighteenth decimal place is material.
        self.lowvol.write_text(json.dumps(data).replace('"equity": 225', '"equity": 225.000000000000000001', 1))
        self.combined(False, companion=False)

    def test_companion_private_and_bounded(self):
        data = self.paired_clocks()
        raw = json.dumps(data)
        for bad in ("{", '{"strategy":"macro6_lowvol_60",' + raw[1:], raw + " "*(512 << 10)):
            self.lowvol.write_text(bad)
            self.combined(False, companion=False)
        self.lowvol.write_text(raw)
        self.lowvol.chmod(0o640)
        self.combined(False, companion=False)
        self.lowvol.chmod(0o600)
        self.etf.parent.chmod(0o750)
        self.combined(False, companion=False)
        self.etf.parent.chmod(0o700)
        self.assertFalse(healthcheck.etf_companion(self.etf, self.ledger, self.lowvol.stat()))
        # A present link, even a dangling one, is never an absent companion.
        self.lowvol.unlink()
        for target in (self.root / "missing", self.etf):
            self.lowvol.symlink_to(target)
            self.combined(False, companion=False)
            self.lowvol.unlink()
        self.lowvol.hardlink_to(self.etf)
        self.assertFalse(healthcheck.etf_forward(self.etf))
        self.lowvol.unlink()
        self.combined(True)

    def test_combined_clocks(self):
        self.clocks()
        good = self.combined(True)
        self.assertEqual(good["etf_status"], "current")
        self.assertEqual(good, self.combined(True, self.env))
        self.routes["tier3_locked"] = False
        self.publish()
        self.assertFalse(self.combined(False)["checks"]["shadow_only"])
        self.routes["tier3_locked"] = True
        self.publish()
        self.etf.unlink()
        self.assertEqual(self.combined(False)["etf_status"], "pending_first_tick")
        self.etf.symlink_to(self.root / "missing")
        self.assertEqual(self.combined(False)["etf_status"], "invalid")

    def test_combined_etf(self):
        self.clocks()
        book = self.ledger["books"][0]
        for obj, key, value in ((book, "equity", 226), (book, "spy_equity", 226),
                                (book, "bps", 10), (book["latest_decision"], "fees", 1),
                                (book["latest_decision"], "cash", -1),
                                (self.ledger, "tier3_locked", False),
                                (self.ledger, "as_of", "2024-03-01T00:00:01Z")):
            old, obj[key] = obj[key], value
            self.etf.write_text(json.dumps(self.ledger))
            self.assertEqual(self.combined(False)["etf_status"], "invalid")
            obj[key] = old
        self.ledger["as_of"] = "2024-02-29T22:04:59Z"
        self.etf.write_text(json.dumps(self.ledger))
        self.assertEqual(self.combined(False)["etf_status"], "stale")
        self.ledger["as_of"] = "2024-03-01T22:05:00Z"
        self.etf.write_text(json.dumps(self.ledger))
        for hour, expected in ((21, "current"), (23, "stale")):
            now = datetime(2024, 3, 4, hour, tzinfo=timezone.utc)
            self.assertEqual(healthcheck.etf_clock(self.etf, now, None), expected)

    def test_combined_options(self):
        self.clocks()
        for bad in (b'{"feed":"opra"}', b'{"feed":"x","feed":"indicative"}',
                    b'{"feed":"indicative","x":NaN}', b'[]', b'{'):
            path = self.record(bad)
            self.assertFalse(self.combined(False)["checks"]["options_snapshots"])
            path.unlink()
        self.snapshot.write_bytes(b'{"feed":"indicative"}')
        self.combined(False)
        self.snapshot.unlink()
        self.combined(False)
        self.snapshot.symlink_to(self.etf)
        self.combined(False)
        self.snapshot.unlink()
        with self.snapshot.open("wb") as f:
            f.truncate((8 << 20)+1)
        self.combined(False)

    def test_options_directory_rejected_before_scan(self):
        self.clocks()
        self.combined(True)
        with patch("os.scandir", side_effect=AssertionError("scanned unsafe inventory")):
            for mode in (0o750, 0o707, 0o1700, 0o500):
                with self.subTest(mode=oct(mode)):
                    self.options.chmod(mode)
                    checks = self.combined(False)["checks"]
                    self.assertEqual([key for key, ok in checks.items() if not ok], ["options_snapshots"])
            self.options.chmod(0o700)
            with patch("os.geteuid", return_value=self.options.stat().st_uid + 1):
                self.assertFalse(self.combined(False)["checks"]["options_snapshots"])
            real = self.options.rename(self.root / "stored")
            self.assertFalse(self.combined(False)["checks"]["options_snapshots"])
            self.options.symlink_to(real, target_is_directory=True)
            self.assertFalse(self.combined(False)["checks"]["options_snapshots"])
            self.options.unlink()
            self.options.touch(mode=0o700)
            self.assertFalse(self.combined(False)["checks"]["options_snapshots"])

    def test_options_home_boundary(self):
        self.clocks()
        home = self.root / "home"
        home.mkdir()
        link = home / "alias"
        link.symlink_to(self.root, target_is_directory=True)
        with patch.object(Path, "home", return_value=home), \
                patch("os.scandir", side_effect=AssertionError("scanned outside home")):
            for folder in (Path("options-snapshots"), self.options,
                           home / ".." / "options-snapshots", link / "options-snapshots",
                           self.root / "home-copy/options-snapshots", home / "other"):
                with self.subTest(folder=folder):
                    self.assertFalse(healthcheck.options_clock(folder, None))

    def test_options_inventory_pins_directory(self):
        self.clocks()
        old = self.root / "previous"
        scan = os.scandir
        original = healthcheck.bounded
        reads = []

        def swap(fd):
            self.options.rename(old)
            self.options.mkdir(mode=0o700)
            return scan(fd)

        def read(*args, **kwargs):
            raw = original(*args, **kwargs)
            reads.append(raw)
            return raw

        expected = self.snapshot.read_bytes()
        with patch.object(Path, "home", return_value=self.root), \
                patch("os.scandir", side_effect=swap), patch.object(healthcheck, "bounded", side_effect=read):
            self.assertFalse(healthcheck.options_clock(self.options, None))
        self.assertEqual(reads, [expected])

    def test_snapshot_count_bound(self):
        self.clocks()
        for i in range(255):
            self.record(json.dumps({"feed": "indicative", "n": i}).encode())
        self.combined(True)
        self.record(b'{"feed":"indicative","n":999}')
        self.combined(False)

    def test_env_metadata_only(self):
        self.clocks()
        with patch("builtins.open", side_effect=AssertionError("opened env")), \
                patch("os.open", side_effect=AssertionError("opened env")), \
                patch("io.open", side_effect=AssertionError("opened env")):
            self.assertTrue(healthcheck.env_metadata(self.env)[0])
        self.env.chmod(0o644)
        self.assertFalse(self.combined(False)["checks"]["env_permissions"])
        self.env.chmod(0o600)
        self.env.parent.chmod(0o750)
        self.combined(False)
        self.env.parent.chmod(0o700)
        other = self.env.with_name("empty")
        self.env.rename(other)
        self.env.symlink_to(other)
        self.combined(False)
        self.env.unlink()
        self.combined(False)
        # A supplied env path may collide with a legitimate input name.
        # Use an empty file and trap any attempt to open that path.
        self.snapshot.unlink()
        self.snapshot.touch(mode=0o600)
        self.options.chmod(0o700)
        original = open

        def guarded(path, *args, **kwargs):
            self.assertNotEqual(Path(path).name, self.snapshot.name)
            return original(path, *args, **kwargs)

        with patch("builtins.open", side_effect=guarded):
            self.assertFalse(self.combined(False, self.snapshot)["checks"]["options_snapshots"])

    def test_env_link_cannot_redirect_clock_reads(self):
        self.clocks()
        self.etf.unlink()
        self.etf.touch(mode=0o600)
        self.env.unlink()
        self.env.symlink_to(self.etf)
        alias = self.root / "alias"
        alias.symlink_to(self.etf.parent, target_is_directory=True)
        original = open

        def guarded(path, *args, **kwargs):
            self.assertNotEqual(Path(path), self.etf, "opened env target through ETF reader")
            return original(path, *args, **kwargs)

        for env in (self.env, alias / self.etf.name):
            with self.subTest(env=env), patch("builtins.open", side_effect=guarded):
                self.assertFalse(self.combined(False, env)["checks"]["env_permissions"])

    def test_real_cli_synthetic_root(self):
        self.clocks()
        now = datetime.now(timezone.utc)
        today = now.replace(hour=0, minute=0, second=0, microsecond=0)
        self.link.unlink()
        new = self.forward / f"close-{int(today.timestamp())}"
        self.folder.rename(new)
        self.folder = new
        self.link.symlink_to(new.name)
        stamp = today.strftime("%Y-%m-%dT00:00:00Z")
        self.snap["generated_at"] = self.snap["recent_receipts"][0]["ts_utc"] = stamp
        self.data["Fleet"][0]["bar_ts"] = (today-healthcheck.timedelta(days=1)).strftime("%Y-%m-%dT00:00:00Z")
        self.publish()
        self.ledger["as_of"] = now.strftime("%Y-%m-%dT%H:%M:%SZ")
        self.etf.write_text(json.dumps(self.ledger))
        args = [sys.executable, "-IS", healthcheck.__file__, "--all-clocks", self.root,
                "--min-free-bytes", "0"]
        first = subprocess.run(args, env={"HOME": str(self.root)}, capture_output=True, check=True)
        second = subprocess.run(args+["--env-file", self.env], env={"HOME": str(self.root)},
                                capture_output=True, check=True)
        self.assertEqual(first.stdout, second.stdout)
        self.assertEqual(first.stderr+second.stderr, b"")
        self.assertTrue(json.loads(first.stdout)["healthy"])
        summary = self.root / "bench/cobalt.bench.json"
        summary.parent.mkdir(mode=0o700)
        summary.touch(mode=0o600)
        for raw, valid in ((bench_fixture(), True), (bench_fixture(status="private-canary"), False)):
            summary.write_bytes(raw)
            run = subprocess.run(args, env={"HOME": str(self.root)}, capture_output=True)
            self.assertEqual(run.returncode, int(not valid))
            self.assertFalse(run.stderr)
            self.assertNotIn(str(self.root).encode(), run.stdout)
            self.assertNotIn(b"private-canary", run.stdout)
            self.assertNotIn(b"f8dc7ebc", run.stdout)
            result = json.loads(run.stdout)
            self.assertIs(result["healthy"], valid)
            self.assertIs(result["checks"].pop("cobalt_bench"), valid)
            self.assertEqual(result["checks"], json.loads(first.stdout)["checks"])
        summary.unlink()
        self.options.chmod(0o750)
        unsafe = subprocess.run(args, env={"HOME": str(self.root)}, capture_output=True)
        self.assertEqual(unsafe.returncode, 1)
        self.assertFalse(unsafe.stderr)
        self.assertNotIn(str(self.root).encode(), unsafe.stdout)
        self.assertFalse(json.loads(unsafe.stdout)["checks"]["options_snapshots"])
        self.options.chmod(0o700)
        self.etf.unlink()
        pending = subprocess.run(args, env={"HOME": str(self.root)}, capture_output=True)
        self.assertEqual(pending.returncode, 1)
        self.assertEqual(json.loads(pending.stdout)["etf_status"], "pending_first_tick")
        for extra in (["--shadow-root", self.root], ["--etf-forward", self.etf]):
            conflict = subprocess.run(args+extra, env={"HOME": str(self.root)}, capture_output=True)
            self.assertEqual(conflict.returncode, 2)
            self.assertFalse(conflict.stdout)


def bench_fixture(**changes):
    doc = dict(schema="gelt.cobalt.bench.v1", evidence="synthetic", status="NOT_QUALIFIED",
               tier3_locked=True, route="ROUTE_SHADOW_ONLY", owner_btc_floor="0.000207247",
               lead_id="f8dc7ebc", holdout_result="FAIL", bench_scope="Train+Val only",
               bench="volcap + lowvol",
               results={name: dict(net_pct="-50/3", max_dd_pct="19.25")
                        for name in ("lead", "batch17", "batch18", "batch20")})
    return json.dumps({**doc, **changes}, separators=(",", ":")).encode()


class BenchChecks(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        home = Path(temp.name).resolve() / "synthetic home"
        self.enterContext(patch.object(Path, "home", return_value=home))
        self.units = Path(__file__).with_name("systemd")
        self.root = home / ".local/state/gelt-shadow"
        self.folder = self.root / "bench"
        self.path = self.folder / "cobalt.bench.json"

    def publish(self, raw=None):
        self.folder.mkdir(mode=0o700, parents=True, exist_ok=True)
        self.path.touch(mode=0o600)
        self.path.write_bytes(bench_fixture() if raw is None else raw)

    def check(self, want):
        self.assertIs(healthcheck.bench_check(self.root), want)
        self.assertIs(healthcheck.templates(self.units), want is not False)

    def test_absence_and_size_boundary(self):
        self.check(None)
        self.assertFalse(self.root.exists())
        self.folder.mkdir(mode=0o700, parents=True)
        self.folder.chmod(0o755)
        self.check(None)
        (self.folder / "not-the-summary.json").write_text("broken")
        self.check(None)
        self.assertFalse(self.path.exists())
        self.publish()
        with patch.object(healthcheck, "bounded", side_effect=AssertionError("unsafe directory read")):
            self.assertFalse(healthcheck.bench_check(self.root))
        self.check(False)
        self.folder.chmod(0o700)
        limit = 64 << 10
        for evidence in ("synthetic", "published"):
            raw = bench_fixture(evidence=evidence).ljust(limit)
            self.publish(raw)
            self.check(True)
            self.assertEqual(self.path.read_bytes(), raw)
            self.path.write_bytes(raw + b" ")
            with patch.object(healthcheck, "bounded", side_effect=AssertionError("oversize read")):
                self.assertFalse(healthcheck.bench_check(self.root))
            self.check(False)
        self.path.unlink()
        self.check(None)

    def test_invalid_schema_or_locks(self):
        for key, value in (("schema", "gelt.cobalt.bench.v2"), ("tier3_locked", False),
                           ("tier3_locked", 1), ("tier3_locked", "true"), ("status", "PASS"),
                           ("route", "other"), ("owner_btc_floor", "0"), ("lead_id", "other"),
                           ("holdout_result", "PASS"), ("evidence", "private"),
                           ("bench_scope", "all"), ("bench", "other"), ("results", {}),
                           ("results", []), ("extra", "private")):
            with self.subTest(key=key, value=value):
                self.publish(bench_fixture(**{key: value}))
                self.check(False)
        self.publish()
        self.check(True)

    def test_corrupt_and_ambiguous_documents(self):
        valid = bench_fixture()
        for raw in (b"", b"{", b"null", b"[]", b"["*1500, valid + b"{}", valid + b"\xff",
                    b'{"tier3_locked":false,' + valid[1:],
                    valid.replace(b'"net_pct"', b'"net_pct":"1","net_pct"', 1),
                    valid.replace(b'"batch18"', b'"other"', 1),
                    valid.replace(b'"net_pct"', b'"other"', 1),
                    valid.replace(b'"-50/3"', b'0'), valid.replace(b'"19.25"', b'null')):
            with self.subTest(size=len(raw)):
                self.assertNotEqual(raw, valid)
                self.publish(raw)
                self.check(False)

    def test_metrics_match_exact_console_bounds(self):
        valid = bench_fixture()
        for net, dd, ok in (("-100", "100", True), ("0", "1/3", True),
                            ("-100.000000000000000001", "0", False),
                            ("1", "100.000000000000000001", False),
                            ("1", "-1/10000", False), ("1/0", "1", False),
                            ("9"*125 + ".994", "0", True), ("9"*125 + ".995", "0", False),
                            ("1e1", "0", False), ("1", "NaN", False), ("1"*513, "0", False)):
            with self.subTest(net=net, dd=dd):
                self.publish(valid.replace(b"-50/3", net.encode()).replace(b"19.25", dd.encode()))
                self.check(ok)

    def test_private_modes_owner_and_links(self):
        self.publish()
        self.check(True)
        with patch.object(os, "geteuid", return_value=os.geteuid()+1):
            self.check(False)
        for path, modes in ((self.path, (0o400, 0o640, 0o644, 0o700, 0o4600)),
                            (self.folder, (0o750, 0o755, 0o1700))):
            for mode in modes:
                with self.subTest(path=path.name, mode=oct(mode)):
                    path.chmod(mode)
                    self.check(False)
            path.chmod(0o600 if path == self.path else 0o700)
            self.check(True)
        alias = self.folder / "alias"
        os.link(self.path, alias)
        self.check(False)
        self.path.unlink()
        self.path.symlink_to(alias)
        self.check(False)
        alias.unlink()
        self.check(False)
        self.path.unlink()
        os.mkfifo(self.path, 0o600)
        self.check(False)
        self.path.unlink()
        self.path.mkdir()
        self.check(False)

    def test_no_ancestor_links_or_traversal(self):
        self.publish()
        for path in (self.folder, self.root, self.root.parent):
            saved = path.rename(path.with_name("saved"))
            path.symlink_to(saved)
            self.check(False)
            path.unlink()
            saved.rename(path)
            self.check(True)
        self.assertFalse(healthcheck.bench_check(self.root / ".." / self.root.name))
        self.assertFalse(healthcheck.bench_check(Path("relative")))
        with patch("os.open", side_effect=AssertionError("opened restricted path")):
            for component in (".gelt-brk150-paper", "gelt-datalake", "sealed-holdout-fixture"):
                self.assertFalse(healthcheck.bench_check(self.root / component))
        self.folder.rename(self.root / "saved")
        self.folder.symlink_to(self.root / "absent")
        self.check(False)

    def test_replaced_before_open(self):
        self.publish()
        original = healthcheck.bounded

        def replace(*args, **kwargs):
            self.path.rename(self.folder / "first")
            self.publish()
            with patch("builtins.open", side_effect=AssertionError("opened replacement")):
                return original(*args, **kwargs)

        with patch.object(healthcheck, "bounded", side_effect=replace):
            self.assertFalse(healthcheck.bench_check(self.root))

    def test_withdrawal_or_replacement_is_not_legacy_absence(self):
        original = healthcheck.bounded
        for change in ("withdraw", "replace", "directory", "edit"):
            self.publish()

            def mutate(*args, **kwargs):
                raw = original(*args, **kwargs)
                if change == "directory":
                    self.folder.rename(self.root / "old")
                    self.publish()
                elif change == "edit":
                    self.path.write_bytes(b"{}")
                elif change == "replace":
                    self.path.rename(self.folder / "saved")
                    self.publish()
                else:
                    self.path.unlink()
                return raw

            with self.subTest(change=change), patch.object(healthcheck, "bounded", side_effect=mutate):
                self.assertFalse(healthcheck.bench_check(self.root))


class ETFForward(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.path = Path(tmp.name).resolve() / "etf.forward.json"
        self.data = dict(schema="gelt.etf.forward.v1", tier3_locked=True, route="ROUTE_SHADOW_ONLY",
                         books=[dict(equity="15000000/68701", spy_equity="201825/824"),
                                dict(equity=225, spy_equity=450)])

    def check(self, healthy, raw=None):
        if raw is None:
            raw = json.dumps(self.data)
        self.path.write_text(raw)
        before = self.path.stat().st_mtime_ns
        output = io.StringIO()
        with patch.object(sys, "argv", ["healthcheck", "--etf-forward", str(self.path)]), redirect_stdout(output):
            self.assertEqual(healthcheck.main(), 0 if healthy else 1)
        self.assertEqual(json.loads(output.getvalue()), {"healthy": healthy, "checks": {"etf_forward": healthy}})
        self.assertEqual(self.path.stat().st_mtime_ns, before)
        self.assertEqual(self.path.read_text(), raw)

    def test_signed_non_equity_fields(self):
        raw = json.dumps(self.data).replace('"equity": 225', '"latest_return": -0.1, "change": -2, "equity": 225')
        self.check(True, raw)
        self.check(False, raw.replace('"equity": 225', '"equity": -0.1'))
        self.check(False, raw.replace('"spy_equity": 450', '"spy_equity": -2'))

    def test_exact_equities(self):
        self.check(True)
        raw = json.dumps(self.data)
        self.check(True, raw.replace("225", "225.00000000000000000000000001"))
        for token in ("true", "false", "null", "NaN", "Infinity", "-1", "0", '"1/0"', '"1/-2"',
                      '"1/2"', '"2/6"', '"01/3"', '"3/1"', '"0.25"', '"-1/3"', '"bad"', '[]', '{}'):
            for key in ("225", "450"):
                with self.subTest(token=token, key=key):
                    self.check(False, raw.replace(key, token))

    def test_contract(self):
        for field, value in (("schema", "other"), ("tier3_locked", 1), ("tier3_locked", False),
                             ("route", "ROUTE_PAPER"), ("books", []), ("books", {}),
                             ("books", [None]), ("books", [dict(equity=1)])):
            self.check(False, json.dumps({**self.data, field: value}))
        self.check(False, '{"tier3_locked":false,' + json.dumps(self.data)[1:])
        self.check(False, "{")
        self.check(False, json.dumps(self.data) + " " * (512 << 10))

    def test_private_paths(self):
        self.assertFalse(healthcheck.etf_forward(self.path))
        self.check(True)
        for name in ("link", "hard"):
            other = self.path.with_name(name)
            if name == "link":
                other.symlink_to(self.path)
            else:
                other.hardlink_to(self.path)
            self.assertFalse(healthcheck.etf_forward(other))
            other.unlink()
        paper = self.path.parent / ".gelt-brk150-paper"
        with patch.object(healthcheck, "bounded", side_effect=AssertionError("Paper access")):
            self.assertFalse(healthcheck.etf_forward(paper / self.path.name))
