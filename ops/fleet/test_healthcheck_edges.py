"""In-process health CLI tests using only temporary exports and fake indicators."""
from contextlib import redirect_stderr, redirect_stdout
from datetime import datetime, timezone
import io
import json
from pathlib import Path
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

    def test_exact_templates(self):
        import shutil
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
