"""Exact synthetic portfolio statistics without loading a cache or engine."""
from datetime import date
from decimal import Decimal, localcontext
from fractions import Fraction as F
import socket
import sys
import unittest
from unittest.mock import patch

with localcontext(), patch.object(sys, "path", sys.path.copy()):
    from research.portfolio import run


class PortfolioEdges(unittest.TestCase):
    def setUp(self):
        self.enterContext(localcontext()).prec = 48
        for name in ("socket", "create_connection", "getaddrinfo"):
            self.enterContext(patch.object(socket, name, side_effect=AssertionError("offline only")))

    def test_constant_correlation(self):
        flat = [Decimal("0.125")] * 3
        varying = [Decimal(x) for x in (-1, 0, 1)]
        for x, y in ((flat, flat), (varying, flat), (flat, varying)):
            self.assertIsNone(run.corr(x, y))
        self.assertEqual(run.corr(varying, varying[::-1]), "-1.000000000000")

    def test_empty_history_and_exact_regime_edges(self):
        day = date(2024, 5, 1)
        with self.assertRaises(KeyError):
            run.regime({}, day)
        for close, label in (("84.9999999999999999", "bear"), ("85", "chop"),
                             ("115", "chop"), ("115.0000000000000001", "bull")):
            tape = {day-62*run.b.DAY: {"c": "100"}, day-2*run.b.DAY: {"c": close}}
            with self.subTest(close=close):
                self.assertEqual(run.regime(tape, day), label)

    def panel(self, label):
        path = [(label, F(1, 3), F(1, 7), F(1, 3)), (label, F(-1, 4), F(0), F(1, 3))]
        paths = {name: path.copy() for name in run.NAMES}
        return list(run.panel(paths, date(2024, 1, 1), 5))

    def test_single_regime_empty_buckets(self):
        for label in ("bull", "bear", "chop"):
            expected = [dict(regime=name, sample_count=2 if name == label else 0,
                             net_return="0.000000000000" if name == label else None)
                        for name in ("bull", "bear", "chop")]
            for row in self.panel(label):
                self.assertEqual(row["regimes"], expected)

    def test_exact_decimal_encoding(self):
        rows = self.panel("bull")
        row = rows[0]
        self.assertEqual(row["curve"][1]["equity"], "13333.333333333333")
        self.assertEqual(row["curve"][2]["equity"], "10000.000000000000")
        self.assertEqual(row["max_drawdown"], "0.250000000000")
        self.assertEqual(row["mean_cash_weight"], "0.333333333333")
        self.assertEqual(row["turnover"], "0.142857142857")
        original = run.b.encode(rows)
        self.assertNotEqual(original, run.b.encode(self.panel("bear")))
        self.assertEqual(original, run.b.encode(self.panel("bull")))
