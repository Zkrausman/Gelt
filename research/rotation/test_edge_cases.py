"""Offline universe and ranking edge cases with aligned invented prices."""
from datetime import date, timedelta
import json
import unittest

from research import rotation


def panel(symbols):
    days = [str(date(2024, 1, 1) + timedelta(days=i)) + "T00:00:00Z"
            for i in range(rotation.PREFIX + 8)]
    return {symbol: [dict(t=t, o=100+i, c=100+i) for i, t in enumerate(days)]
            for symbol in symbols}


class RotationEdges(unittest.TestCase):
    def test_incomplete_universes(self):
        for symbols in ((), rotation.SYMBOLS[:1], rotation.SYMBOLS[:-1]):
            with self.subTest(size=len(symbols)), self.assertRaisesRegex(ValueError, "all six"):
                rotation.replay(panel(symbols), k=1)

    def test_positive_ties_and_deterministic_order(self):
        expected = sorted(rotation.SYMBOLS)
        original = panel(rotation.SYMBOLS)
        report = rotation.replay(original, k=2)
        reversed_input = dict(reversed(original.items()))
        self.assertEqual(json.dumps(report, allow_nan=False),
                         json.dumps(rotation.replay(reversed_input, k=2), allow_nan=False))
        closes = {s: [row["c"] for row in rows] for s, rows in reversed_input.items()}
        for method in rotation.CANDIDATES:
            self.assertEqual(rotation.rank(closes, rotation.PREFIX, method), expected)
            for run in report["runs"].values():
                first, second = run["books"][method]["decisions"]
                self.assertEqual(first["target"], expected[:2])
                self.assertEqual([fill[0] for fill in first["fills"]], expected[:2])
                self.assertEqual(second["target"], expected[:2])
                self.assertEqual(second["fills"], [])

    def test_flat_ties_remain_in_cash(self):
        data = panel(rotation.SYMBOLS)
        for rows in data.values():
            for row in rows:
                row.update(o=100, c=100)
        for run in rotation.replay(data)["runs"].values():
            for method in rotation.CANDIDATES:
                book = run["books"][method]
                self.assertEqual(book["trades"], 0)
                self.assertEqual(book["returns"], [0] * 8)
                self.assertEqual(book["decisions"][0]["status"], "FILTER_CASH")
