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
