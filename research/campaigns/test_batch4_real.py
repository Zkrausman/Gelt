"""Local fixtures only. Never open either historical lake."""
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

from research.campaigns import batch4_ensemble as b


class RealEnsemble(unittest.TestCase):
    def setUp(self):
        block = patch("socket.socket", side_effect=AssertionError("network"))
        block.start()
        self.addCleanup(block.stop)

    def test_concordance(self):
        rows = [dict(t=str(i), c=c) for i, c in enumerate([10, 11, 9, 8, 12])]
        self.assertTrue(b.concordance(rows, rows, 30)["passed"])
        partial = b.concordance(rows, rows[:2]+rows[3:], 30)
        self.assertEqual((partial["matched"], partial["pairs"]), (4, 2))
        self.assertFalse(partial["passed"])
        self.assertFalse(b.concordance(rows, [dict(r, c=r["c"]*2) for r in rows], 30)["passed"])
        self.assertIsNone(b.concordance(rows, [], 30)["correlation"])

    def test_two_sided_switch_costs(self):
        prices = (list(range(160)), *[{s: [1.]*160 for s in b.COSTS} for _ in range(2)])
        for m in (1, 2, 3):
            with patch.object(b.rotation, "rank", side_effect=[[b.BTC], ["SOL/USD"]]):
                book = b.tiered_book(prices, "raw", m)
            self.assertEqual(book["trades"], 3)
            self.assertAlmostEqual(b.metrics(book["returns"])["net"],
                                   .5*((1-.003*m)**2*(1-.0055*m)-1))

    def test_pin_and_write_once(self):
        with tempfile.TemporaryDirectory() as tmp:
            args = ["--lake", tmp, "--out-dir", tmp, "--manifest-sha256"]
            with self.assertRaises(ValueError):
                b.main(args+["0"*64])
            with self.assertRaises(ValueError):
                b.main(args+[b.COINBASE_PIN])
            check = b.concordance([], [], 30)
            with patch.object(b, "inputs", return_value=({}, {"fixture": check})), \
                    patch.object(b, "real_ensemble", return_value=({}, ["fixture"])) as score:
                b.main(args+[b.COINBASE_PIN])
                with self.assertRaises(FileExistsError):
                    b.main(args+[b.COINBASE_PIN])
                score.assert_called_once()
            receipt = json.loads((Path(tmp)/"batch4-real-ensemble-report.json").read_bytes())
            self.assertFalse(receipt["concordant"])
            self.assertIs(receipt["tier3_locked"], True)
            self.assertEqual(receipt["qualification"], "NONE_QUALIFIED")

    def test_full_synthetic_input_shape(self):
        paths = b.panel(101, 102, 365)
        hourly = {s: [dict(zip("ohlc", row)) for row in rows] for s, rows in paths.items()}
        with patch.object(b, "infer", return_value=dict(passed=False, pbo=.7,
                                                      family="SHORT", overlay="SHORT")):
            runs, _ = b.real_ensemble({"1Hour": hourly})
        for run in runs.values():
            self.assertEqual(set(run["summary"]), {*b.TRIALS, "ab"})
            self.assertEqual(run["summary"]["overlay"]["days"], 365)
            self.assertFalse(run["statistical_pass"])

    def test_frozen_receipt(self):
        path = Path(__file__).resolve().parents[2]/"docs/research/batch4-real-ensemble-report.json"
        raw = path.read_bytes()
        self.assertEqual(b.lake.digest(raw), "317c87f4a8879f3d48d5d8154d990d36d0ba094d4b7d6df070972a7199ff3af6")
        report = json.loads(raw)
        self.assertEqual(report["manifest_sha256"], b.COINBASE_PIN)
        self.assertEqual(report["alpaca_sha256"], b.ALPACA_PIN)
        self.assertFalse(report["concordant"])
        self.assertEqual(report["window_utc"], list(b.WINDOW))
        self.assertTrue(all(not run["statistical_pass"] for run in report["results"].values()))
