import unittest
from datetime import date
from decimal import Decimal
from fractions import Fraction as F

import run


class PortfolioTest(unittest.TestCase):
    def test_regime(self):
        d = date(2022, 1, 1)
        for close, expected in [(116, "bull"), (115, "chop"), (85, "chop"), (84, "bear")]:
            tape = {d-i*run.b.DAY: {"c": p} for i, p in [(2, close), (62, 100)]}
            self.assertEqual(run.regime(tape, d), expected)

    def test_chain(self):
        path = [("bull", F(1, 2), F(1), F(0)), ("chop", F(-1, 3), F(1), F(1))]
        paths = {k: path for k in run.NAMES}
        paths["B"] = [("bull", F(0), F(0), F(1))]*2
        rows = list(run.panel(paths, date(2022, 12, 31), 5))
        self.assertEqual(Decimal(rows[0]["net_return"]), 0)
        self.assertEqual(rows[0]["max_drawdown"], "0.333333333333")
        self.assertEqual(rows[0]["mean_cash_weight"], "0.500000000000")
        self.assertIsNone(rows[0]["correlations"]["A-B"])
        self.assertEqual(Decimal(rows[0]["correlations"]["A-C"]), 1)
        self.assertIsNone(rows[1]["sharpe"])
        self.assertEqual(run.b.encode(rows), run.b.encode(list(run.panel(paths, date(2022, 12, 31), 5))))
