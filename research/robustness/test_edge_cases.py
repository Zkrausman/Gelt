"""Synthetic exact cost paths for the offline robustness scorer."""
from datetime import date
from fractions import Fraction as F
import sys
import unittest
from unittest.mock import patch

# The script imports its local helpers by extending the module search path.
with patch.object(sys, "path", sys.path.copy()):
    from research.robustness import run


class RobustnessEdges(unittest.TestCase):
    def setUp(self):
        self.day = date(2024, 1, 1)
        self.tape = {self.day + i * run.b.DAY: {"o": "1", "c": "1"}
                     for i in range(-152, 1)}

    def score(self, tape, costs):
        with patch.object(run.daily, "FOLDS", [(self.day, self.day)]), \
                patch.object(run, "COSTS", costs):
            return run.score(tape, "hold", (), 0)

    def test_round_trip_fee_and_extreme_slippage(self):
        # At 9950 bp, 10000 * .9975 / 1.995 buys exactly 5000 units.
        # The sale grosses 25, above the scorer's minimum, before its fee.
        result = self.score(self.tape, (0, 9950))
        for bp, proceeds in ((0, F("9950.0625")), (9950, F("24.9375"))):
            net = proceeds / 10000 - 1
            self.assertEqual(result[bp], (net, -net))

    def test_fixed_fee_at_minimum_notional(self):
        # Pure benchmark arithmetic used by score. No orders or provider.
        for amount in (F("9.999999"), F(10)):
            cash, units, turnover = run.b.trade(amount, F(0), F(1), F(1), F(0))
            if amount < 10:
                self.assertEqual((cash, units, turnover), (amount, 0, 0))
            else:
                self.assertEqual((cash, units, turnover), (0, F("9.975"), 1))

    def test_sale_minimum_after_extreme_slippage(self):
        # One basis point on 10000 units at price 1 changes proceeds by 1.
        def sell(bp):
            return run.b.trade(F(0), F(10000), F(1), F(0), F(bp, 10000))

        self.assertEqual(sell(9991), (0, 10000, 0))  # Gross 9, retain all units.
        self.assertEqual(sell(9990), (F("9.975"), 0, F(1, 1000)))  # Gross 10.

    def test_empty_and_short_return_spreads(self):
        with self.assertRaises(ValueError):
            run.spread([])
        self.assertEqual(run.spread([F(-1, 8)]),
                         dict(min="-12.50", median="-12.50", max="-12.50"))
        self.assertEqual(run.spread([F(1, 4), F(-1, 8)]),
                         dict(min="-12.50", median="6.25", max="25.00"))

    def test_incomplete_price_history(self):
        for tape in ({}, {self.day: self.tape[self.day]}):
            with self.assertRaises(KeyError):
                self.score(tape, run.COSTS)

    def test_reproducible_independent_cost_paths(self):
        self.tape[self.day]["c"] = "0.5"
        first = self.score(self.tape, run.COSTS)
        self.assertLess(first[10][0], first[5][0])
        self.assertEqual(first, self.score(dict(reversed(self.tape.items())), (10, 5)))
        self.assertEqual(first, self.score(self.tape, run.COSTS))
