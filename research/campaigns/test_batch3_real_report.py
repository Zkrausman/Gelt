"""Verify the published receipt offline without opening any market data."""
import json
from pathlib import Path
import unittest

from research.campaigns import batch3_cross_asset as batch
from research.datalake import lake


REPORT = Path(__file__).resolve().parents[2] / "docs/research/batch3-cross-asset-campaign.json"
PIN = "28ac3f3623ed141dd5f89a3ab3c1389f26679d32c78d113cdc08955eb816b5d7"


class PublishedBatch3(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.report = json.loads(REPORT.read_bytes())
        cls.doc = REPORT.with_suffix(".md").read_text()

    def test_published_receipt(self):
        self.assertEqual(lake.digest(REPORT.read_bytes()),
                         "d098e70bdb2a2dc09fa4dc1a6922d86ad337a58e56323de95e32ab7104c09327")
        self.assertEqual(lake.digest(self.doc.encode()),
                         "ef05b93695ac30be0052be4c325b7a6759628ffe0e107d975adcab221059358d")
        original = self.report.copy()
        snapshot = original.pop("snapshot")
        self.assertEqual(lake.digest(lake.encode(original)), snapshot["campaign_json_sha256"])
        self.assertEqual(snapshot["common_daily_bounds_utc"],
                         ["2021-11-18T00:00:00Z", "2026-12-22T00:00:00Z"])
        self.assertEqual(snapshot["common_observed_days"], 1442)

    def test_catalog_and_coverage(self):
        snapshot = self.report["snapshot"]
        payload = snapshot["manifest"]
        self.assertEqual(payload["schema_version"], 1)
        self.assertEqual(lake.digest(lake.encode(payload)), PIN)
        self.assertEqual(self.report["manifest_sha256"], PIN)
        self.assertIn(PIN, self.doc)
        self.assertEqual(snapshot["audit"], "GAP")
        self.assertEqual(snapshot["export_manifest"], "GAP")
        series = payload["series"]
        self.assertEqual(set(series), {f"{s}:{f}" for s in batch.COINS for f in lake.STEPS})
        self.assertEqual(set(snapshot["missing_intervals"]), set(series))
        for key, entry in series.items():
            symbol, frame = key.split(":")
            self.assertEqual((entry["symbol"], entry["timeframe"]), (symbol, frame))
            self.assertEqual(entry["source"], lake.alpaca.SOURCE)
            self.assertEqual(entry["feed"], "us")
            self.assertRegex(entry["sha256"], "^[a-f0-9]{64}$")
            self.assertEqual(entry["fetched_at"][:10], snapshot["fetch_date_utc"])
            self.assertEqual(entry["start"], "2021-01-01T00:00:00Z")
            slots = (lake.parse(entry["end"]) - lake.parse(entry["start"])) // lake.STEPS[frame]
            self.assertGreater(entry["count"], 0)
            self.assertEqual(slots - entry["count"], snapshot["missing_intervals"][key])
            if frame == "1Day":
                c = self.report["coverage"][symbol]
                self.assertEqual((c["count"], c["first"], c["last"], c["sha256"]),
                                 (entry["count"], entry["minimum"], entry["maximum"], entry["sha256"]))
                missing = sum((lake.parse(b) - lake.parse(a)) // batch.DAY for a, b in c["gaps"])
                self.assertEqual(missing, slots - entry["count"])
                self.assertEqual(c["status"], "GAP" if missing else "PASS")
                self.assertIn(f"| {symbol} | {c['status']} | {c['count']} |", self.doc)

    def test_frozen_matrix_refused_before_evaluation(self):
        report = self.report
        self.assertEqual(report["schema"], "gelt.batch3.cross_asset.v1")
        self.assertEqual(report["protocol_sha256"], batch.PIN)
        self.assertEqual(report["freeze_commit"], batch.FREEZE)
        self.assertEqual(report["N_trials"], 60)
        self.assertEqual([r["trial"] for r in report["rows"]], list(batch.TRIALS))
        self.assertEqual({s for s, c in report["coverage"].items() if c["gaps"]},
                         {"AVAX/USD", "SOL/USD"})
        expected = batch.unscored("MISSING_OR_UNVERIFIED_HISTORY", report["coverage"], PIN)
        self.assertEqual({k: v for k, v in report.items() if k != "snapshot"}, expected)
        self.assertIn("60 preregistered trials · 0 scored", self.doc)
        self.assertNotIn("No provider requests", self.doc)
        self.assertEqual(self.doc.count("| UNSCORED |"), 60)
