"""In-memory regime and cost checks."""
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

from research.campaigns import batch4_ensemble as common, batch5_regime_decay as b


class RealDecay(unittest.TestCase):
    def setUp(self):
        block = patch("socket.socket", side_effect=AssertionError("network"))
        block.start()
        self.addCleanup(block.stop)

    def test_segment_cost_and_overnight(self):
        bars = [dict(t="a", o=100, c=110), dict(t="b", o=90, c=121)]
        for bp in (30, 55, 60, 110, 90, 165):
            a, z = b.segment(bars, bp)
            self.assertAlmostEqual((1+a["return"])*(1+z["return"]), 1.21*(1-bp/10000)**2)
            self.assertEqual(z["slippage_bps"], bp)

    def test_cli_fixture(self):
        start = b.lake.parse("2020-01-01T00:00:00Z")
        bars = [dict(t=b.lake.stamp(start+i*b.lake.STEPS["1Day"]), o=100, c=100+i%7)
                for i in range(320)]
        data = {"1Day": {s: bars for s in b.lake.SYMBOLS}}
        with tempfile.TemporaryDirectory() as tmp:
            args = ["--lake", tmp, "--out-dir", tmp, "--manifest-sha256", common.COINBASE_PIN]
            with self.assertRaises(ValueError):
                b.main(args)
            with patch.object(common, "inputs", return_value=(data, {"x": common.concordance([], [], 30)})), \
                    patch.object(b.monitor, "_bounds", return_value=None):
                b.main(args)
                with self.assertRaises(FileExistsError):
                    b.main(args)
            report = json.loads((Path(tmp)/"batch5-real-regime-report.json").read_bytes())
            self.assertIs(report["tier3_locked"], True)
            self.assertFalse(report["concordant"])
            self.assertEqual(report["qualification"], "NONE_QUALIFIED")
            self.assertEqual(len(report["results"]), 3)
            for outcomes in report["results"].values():
                self.assertEqual(set(outcomes), set(b.lake.SYMBOLS))
                for row in outcomes.values():
                    self.assertEqual(row["forward_start"], bars[160]["t"])
                    self.assertEqual(row["forward_days"], 160)

    def test_frozen_receipt(self):
        path = Path(__file__).resolve().parents[2]/"docs/research/batch5-real-regime-report.json"
        raw = path.read_bytes()
        self.assertEqual(b.lake.digest(raw), "48c60596b8fce254022a5391297ad016bc8c38492e70e3caf0b3d58e7f032874")
        report = json.loads(raw)
        self.assertEqual(report["window_utc"], list(b.WINDOW))
        self.assertTrue(report["concordant"])
        self.assertEqual(report["qualification"], "NONE_QUALIFIED")
        for result in report["results"].values():
            self.assertTrue(all(r["forward"]["net"] < 0 for r in result.values()))
