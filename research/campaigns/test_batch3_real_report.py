"""Verify the published receipt offline without opening any market data."""
import json
from pathlib import Path
import unittest
from tempfile import TemporaryDirectory

from research.campaigns import batch3_cross_asset as batch
from research.datalake import lake


REPORT = Path(__file__).resolve().parents[2] / "docs/research/batch3-cross-asset-campaign.json"
PIN = "28ac3f3623ed141dd5f89a3ab3c1389f26679d32c78d113cdc08955eb816b5d7"


class ArchivedAlpacaBatch3(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        archive = json.loads(REPORT.read_bytes())["snapshot"]["alpaca_631"]
        cls.report = archive["report"]
        cls.doc = archive["markdown"]

    def test_published_receipt(self):
        self.assertEqual(lake.digest(lake.encode(self.report)),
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


class CoinbaseBatch3(unittest.TestCase):
    def test_provider_gate(self):
        with TemporaryDirectory() as tmp:
            root = Path(tmp)
            day = lake.parse("2026-01-01T00:00:00Z")
            end = day + batch.DAY
            row = dict(t=lake.stamp(day), o=2, h=3, l=1, c=2, v=0)
            entry = lake.store(root, [row], symbol="BTC/USD", timeframe="1Day",
                               source=lake.coinbase.SOURCE, feed="exchange",
                               start=row["t"], end=lake.stamp(end), fetched_at=lake.stamp(end))
            for extra, expected in [
                ({}, "PASS"),
                ({"ETH/USD:1Day": dict(entry, source=lake.alpaca.SOURCE, feed="us")}, "BAD_CATALOG"),
                ({"BTC/USD:1Day": dict(entry, feed="us")}, "BAD_CATALOG"),
                ({"BTC/USD:1Day": dict(entry, source="unverified")}, "BAD_CATALOG"),
            ]:
                lake.publish(root, {"BTC/USD:1Day": entry, **extra})
                pin = json.loads((root/"manifest.json").read_bytes())["sha256"]
                coverage, panel, _ = batch.history(root, pin, end)
                self.assertEqual(coverage["BTC/USD"]["status"], expected)
                self.assertEqual(bool(panel), expected == "PASS")

    def test_pinned_history(self):
        report = json.loads(REPORT.read_bytes())
        snapshot = report.pop("snapshot")
        self.assertEqual(lake.digest(lake.encode(report)), snapshot["campaign_json_sha256"])
        self.assertEqual(lake.digest(lake.encode(snapshot["manifest"])), report["manifest_sha256"])
        series = snapshot["manifest"]["series"]
        self.assertEqual(set(series), {f"{s}:{f}" for s in batch.COINS for f in lake.STEPS})
        self.assertEqual(lake.provenance(series), (lake.coinbase.SOURCE, "exchange"))
        self.assertEqual((snapshot["audit"], snapshot["export_manifest"]), ("PASS", "PASS"))
        src = snapshot["archive"]
        self.assertEqual(set(src["entries"]), set(series))
        self.assertEqual(lake.provenance(src["entries"]), lake.provenance(series))
        self.assertEqual(lake.common_days(src["entries"], src["reports"]),
                         tuple(map(lake.parse, snapshot["joint_window"])))
        for frame, step in lake.STEPS.items():
            original = {k: e for k, e in src["entries"].items() if e["timeframe"] == frame}
            start, end = lake.common_days(original, src["reports"])
            self.assertGreaterEqual((end-start).days, 574)
            for key, e in original.items():
                selected = series[key]
                self.assertEqual((selected["symbol"], selected["timeframe"]), tuple(key.split(":")))
                self.assertEqual(selected["fetched_at"], e["fetched_at"])
                self.assertEqual(selected["count"], (end-start)//step)
                self.assertEqual(selected["minimum"], lake.stamp(start))
                self.assertEqual(selected["maximum"], lake.stamp(end-step))
                gaps = src["reports"][key]["gaps"]
                missing = sum((lake.parse(b)-lake.parse(a))//step for a, b in gaps)
                self.assertEqual(e["count"]+missing, (lake.parse(e["end"])-lake.parse(e["start"]))//step)
                if frame == "1Day":
                    coverage = report["coverage"][selected["symbol"]]
                    self.assertEqual(coverage["status"], "PASS")
                    self.assertEqual(coverage["sha256"], selected["sha256"])
                    self.assertEqual(coverage["count"], selected["count"])

    def test_frozen_coinbase_matrix(self):
        raw = REPORT.read_bytes()
        doc = REPORT.with_suffix(".md").read_text()
        self.assertEqual(lake.digest(raw),
                         "11ed49bc482a794f5377eedc9fdf2bcdc4d783b2065f9cc44c173e8eff060312")
        self.assertEqual(lake.digest(doc.encode()),
                         "0df9a8bacafdc7cfe2d463aea336a4de5d1afbec75ed8951572b9f0077390950")
        report = json.loads(raw)
        self.assertEqual(report["status"], "SCORED")
        self.assertEqual(report["protocol_sha256"], batch.PIN)
        self.assertEqual(report["freeze_commit"], batch.FREEZE)
        self.assertIn(report["manifest_sha256"], doc)
        self.assertIn(PIN, doc)
        self.assertEqual(report["N_trials"], 60)
        self.assertEqual([r["trial"] for r in report["rows"]], list(batch.TRIALS))
        self.assertEqual(report["go_allowlist_expansion_request"], [])
        self.assertEqual(doc.count("| REJECTED |"), 60)
        daily = {k: v for k, v in report["snapshot"]["manifest"]["series"].items()
                 if v["timeframe"] == "1Day"}
        self.assertEqual(report["split"], lake.split(daily))
        keys = set(batch.TRIALS) | {"AB"}
        self.assertEqual(set(report["correlation"]), keys)
        for row in report["rows"]:
            self.assertEqual(set(report["correlation"][row["trial"]]), keys)
            self.assertEqual(set(row["net_by_bp"]), {"5", "10", "15"})
            self.assertIsNotNone(row["holdout"])
            self.assertFalse(row["selected"])
            self.assertFalse(batch.qualifies(row))
            self.assertEqual(row["status"], "REJECTED")
