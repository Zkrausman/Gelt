"""Offline UTC bar validation and immutable catalog regression tests."""

import hashlib
import io
import json
import sys
import tempfile
import unittest
from contextlib import redirect_stdout
from datetime import datetime, timedelta, timezone
from pathlib import Path
from types import SimpleNamespace
from unittest.mock import patch

from research.datalake import __main__ as cli, lake


START = datetime(2024, 2, 28, 22, tzinfo=timezone.utc)
HOUR = timedelta(hours=1)
END = START + 8 * HOUR
KEY = "BTC/USD:1Hour"


class FrozenClock(datetime):
    @classmethod
    def now(cls, tz=None):
        return END.astimezone(tz)


def bar(index):
    return dict(t=lake.stamp(START + index * HOUR), o=100, h=105,
                l=95, c=101, v=index + 1)


class CorruptionAndGaps(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.manifest = self.root / "manifest.json"
        self.rows = [bar(i) for i in range(8)]

    def command(self, action, expected, rows=None):
        args = ["lake", action, "--dir", str(self.root)]
        if action == "sync":
            args.extend(["--symbol", "BTC/USD", "--timeframe", "1Hour",
                         "--start", lake.stamp(START)])

        def fixture_bars(*args):
            self.assertIsNotNone(rows, "unexpected data request")
            return iter(rows)

        source = SimpleNamespace(bars=fixture_bars, SOURCE="synthetic")
        output = io.StringIO()
        with patch.object(lake, "alpaca", source), patch.object(lake, "datetime", FrozenClock), \
                patch.object(cli, "datetime", FrozenClock), patch.object(sys, "argv", args), \
                redirect_stdout(output):
            code = cli.main()
        result = json.loads(output.getvalue())
        self.assertEqual(result["status"], expected)
        self.assertEqual(code, int(expected != "PASS"))
        return result

    def rejected(self, rows, error):
        result = self.command("sync", "INVALID", rows)
        self.assertEqual(result["series"][KEY]["errors"], [error])
        self.assertIs(result["published"], False)
        self.assertFalse(self.manifest.exists())

    def test_gap_alignment_without_imputation(self):
        observed = [bar(i) for i in (1, 2, 5, 6)]
        expected = [
            ["2024-02-28T22:00:00Z", "2024-02-28T23:00:00Z"],
            ["2024-02-29T01:00:00Z", "2024-02-29T03:00:00Z"],
            ["2024-02-29T05:00:00Z", "2024-02-29T06:00:00Z"],
        ]
        self.command("sync", "GAP", observed)
        before = self.manifest.read_bytes()
        for action in ("audit", "export-manifest"):
            report = self.command(action, "GAP")
            self.assertEqual(report["series"][KEY]["gaps"], expected)
            self.assertNotIn("split", report)
        self.assertEqual(self.manifest.read_bytes(), before)
        entry = lake.catalog(self.root)[KEY]
        self.assertEqual(entry["count"], 4)
        self.assertEqual(lake.read(self.root, entry), [bar(i) for i in (1, 2, 5, 6)])

    def test_no_observations_no_publication(self):
        report = self.command("sync", "GAP", [])
        self.assertEqual(report["series"][KEY]["gaps"], [[lake.stamp(START), lake.stamp(END)]])
        self.assertIs(report["published"], False)
        self.assertFalse(self.manifest.exists())

    def test_off_grid_does_not_fill_slot(self):
        self.rows[2]["t"] = "2024-02-29T00:01:00Z"
        report = self.command("sync", "INVALID", self.rows)["series"][KEY]
        self.assertEqual(report["errors"], ["off_grid_or_range"])
        self.assertEqual(report["gaps"], [["2024-02-29T00:00:00Z", "2024-02-29T01:00:00Z"]])
        self.assertFalse(self.manifest.exists())

    def test_out_of_order(self):
        self.rows[2], self.rows[3] = self.rows[3], self.rows[2]
        self.rejected(self.rows, "non_monotonic")

    def test_duplicate_instant_with_equivalent_offset(self):
        self.rows.insert(3, dict(bar(2), t="2024-02-29T01:00:00+01:00"))
        self.rejected(self.rows, "duplicate")

    def test_nonpositive_prices(self):
        for field in "ohlc":
            for value in (0, -1):
                with self.subTest(field=field, value=value):
                    rows = self.rows.copy()
                    rows[4] = dict(bar(4), **{field: value})
                    self.rejected(rows, "invalid_price")

    def test_negative_volume(self):
        self.rows[4]["v"] = -1
        self.rejected(self.rows, "invalid_volume")

    def test_zero_volume_is_an_observed_bar(self):
        self.rows[4]["v"] = 0
        self.command("sync", "PASS", self.rows)
        exported = self.command("export-manifest", "PASS")
        self.assertIn("split", exported)
        entry = exported["series"][KEY]
        self.assertEqual(entry["count"], 8)
        self.assertEqual(lake.read(self.root, entry)[4], dict(bar(4), v=0))

    def test_manifest_sha256_tamper(self):
        self.command("sync", "PASS", self.rows)
        envelope = json.loads(self.manifest.read_bytes())
        payload = envelope["manifest"]
        canonical = json.dumps(payload, sort_keys=True, separators=(",", ":")) + "\n"
        self.assertEqual(envelope["sha256"], hashlib.sha256(canonical.encode()).hexdigest())
        self.assertEqual(lake.catalog(self.root), payload["series"])
        payload["series"][KEY]["count"] += 1
        self.manifest.write_text(json.dumps(envelope), encoding="utf-8")
        with self.assertRaises(lake.CatalogError):
            lake.catalog(self.root)
        self.assertEqual(self.command("export-manifest", "CHECKSUM"), {"status": "CHECKSUM"})
