"""Invented prices only. Run with python3 -IBS research/robustness/test_run.py."""
from datetime import date
from fractions import Fraction as F
from pathlib import Path
import json
import sys
import tempfile
import unittest
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parent))
import run as r


class Diagnostics(unittest.TestCase):
    def test_lag_and_strict_breakout(self):
        for name, (_, grid) in r.GRIDS.items():
            for params in grid:
                prefix = max(152, params[0]+2)
                prices = [F(10)] * (prefix+2)
                prices[prefix-1:] = [F(11), F(1), F(1)]
                self.assertEqual(r.targets(name, params, prices, 2), [False, True])
        closes = [F(10)] * 173
        closes[0], closes[170] = F(12), F(11)
        self.assertEqual(r.targets("BRK150", (170,), closes, 1), [False])

    def test_shift_costs_and_cross_reset_peak(self):
        start = date(2022, 1, 1)
        tape = {start+i*r.b.DAY: dict(o="100", c="100") for i in range(-159, 2)}
        tape[start]["c"] = "80"
        tape[start+r.b.DAY]["c"] = "50"
        folds = [(d, d) for d in (start, start+r.b.DAY)]
        with patch.object(r.daily, "FOLDS", folds):
            base = r.score(tape, "hold", (), 0)
            early = r.score(tape, "hold", (), -7)
            for bp in r.COSTS:
                self.assertLess(base[bp][0], F(-6, 10))
                self.assertEqual(base[bp][1], -base[bp][0])
                self.assertGreater(early[bp][0], F(-2, 100))
                self.assertLess(early[bp][0], 0)
            self.assertLess(early[10][0], early[5][0])
            del tape[start-7*r.b.DAY]
            with self.assertRaises(KeyError):
                r.score(tape, "hold", (), -7)

    def test_flat_fixture_reports_and_reference_guard(self):
        start = date(2022, 1, 1)
        tape = {start+i*r.b.DAY: dict.fromkeys("ohlc", "100") for i in range(-352, 2)}
        expected = {}
        for bp in r.COSTS:
            path = r.b.fold(tape, start, start+r.b.DAY, F(bp, 10000))[0]
            _, stats = r.b.summarize(path, start)
            for source in ("hold", "sma", "brk150"):
                key = ("ETH/USD", source, f"taker25-slip{bp}")
                expected[key] = ((stats["net_return"], stats["max_drawdown"]) if source == "hold"
                                 else (r.b.display(F(0)),)*2)
        datasets = {"ETH/USD": tape}
        with (patch.object(r.daily, "FOLDS", [(start, start+r.b.DAY)]),
              patch.object(r.b, "load", return_value=datasets),
              patch.object(r, "reproduce", side_effect=lambda _: expected.copy()),
              tempfile.TemporaryDirectory() as tmp):
            out = Path(tmp)
            r.main(None, out)
            files = {p: p.read_bytes() for p in out.iterdir()}
            r.main(None, out)
            self.assertEqual(files, {p: p.read_bytes() for p in out.iterdir()})
            rows = json.loads(files[out / "strategy-robustness-report.json"])["rows"]
            self.assertEqual([row["neighbors"] for row in rows], [8, 8, 8, 4])
            for row in rows:
                self.assertEqual(row["verdict"], "ROBUST_PLATEAU")
                for cost in row["costs"]:
                    self.assertEqual([o["days"] for o in cost["offsets"]], list(r.SHIFTS))
            expected[key] = ("bad", "reference")
            with self.assertRaisesRegex(ValueError, "center mismatch"):
                r.analyze(None)

    def test_boundaries(self):
        good = (F(3, 4), 4, True)
        self.assertEqual(r.verdict([good, good]), "ROBUST_PLATEAU")
        for bad in [(F(1, 4), 5, True), (1, 1, True)]:
            self.assertEqual(r.verdict([good, bad]), "FRAGILE_SPIKE")
        for mixed in [(F(1, 2), 5, True), (1, 3, True), (1, 4, False)]:
            self.assertEqual(r.verdict([mixed, good]), "MIXED")

    def test_exact_wins_and_matched_holds(self):
        def pair(n):
            return {bp: (F(n), abs(F(n))) for bp in r.COSTS}
        shifted = {s: (pair(0), pair(F(s, 1000))) for s in r.SHIFTS}
        row = r.summarize([pair(0), pair(F(1, 10**9)), pair(F(-1, 2)), pair(1)], shifted)
        for cost in row["costs"]:
            self.assertEqual(cost["beat_hold_pct"], "50.00")
            self.assertEqual(cost["offset_wins"], 4)
            self.assertEqual(cost["worst_neighbor_dd_pct"], "100.00")
            self.assertEqual(cost["neighbor_net_pct"]["median"], "0.00")
            self.assertEqual(cost["excess_pp"]["median"], "3.00")


if __name__ == "__main__":
    unittest.main()
