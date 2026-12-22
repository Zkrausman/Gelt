"""Synthetic, offline relations for daily returns and ordered trade P&Ls."""

import json
import math
import random
import unittest

from research.stats.baseline import PIN, RULES, baseline, dates, returns
from research.stats.bootstrap import bootstrap, samples
from research.stats.pbo import pbo
from research.stats.spa import spa
from research.stats.tail import tail, trades


class DailyStats(unittest.TestCase):
    def setUp(self):
        # Dyadic fractions make a common power-of-two unit change exact.
        rng = random.Random(596)
        self.rows = [tuple(rng.randint(-15, 17) / 1024 for _ in range(3))
                     for _ in range(160)]
        self.control = [rng.randint(-4, 4) / 1024 for _ in self.rows]
        self.x = [row[0] for row in self.rows]
        self.draws = dict(seed=596, n_boot=64)

    def test_constant_series(self):
        for value in (-0.01, 0, 0.01):
            with self.subTest(value=value):
                flat = [value] * 160
                mixed = list(zip(self.x, flat))
                self.assertEqual(pbo(mixed), "ZERO_VARIANCE")
                self.assertEqual(spa(mixed, n_trades=15), "ZERO_VARIANCE")
                self.assertEqual(bootstrap(flat), "ZERO_VARIANCE")
                self.assertEqual(tail(flat), "ZERO_VARIANCE")
                self.assertEqual(trades(flat[:15]), "ZERO_VARIANCE")
        # A varying candidate can still have a constant relative return.
        shifted = [v + 1/1024 for v in self.x]
        self.assertEqual(spa(list(zip(shifted)), self.x, n_trades=15), "ZERO_VARIANCE")

    def test_empty_and_below_minimum(self):
        for n in (0, 1, 159):
            with self.subTest(days=n):
                self.assertEqual(pbo(self.rows[:n]), "INSUFFICIENT_SAMPLES")
                self.assertEqual(spa(self.rows[:n], n_trades=15), "INSUFFICIENT_SAMPLES")
                self.assertEqual(bootstrap(self.x[:n]), "INSUFFICIENT_SAMPLES")
                self.assertEqual(tail(self.x[:n]), "INSUFFICIENT_SAMPLES")
                self.assertEqual(trades(self.x[:min(n, 14)]), "INSUFFICIENT_SAMPLES")

    def test_nonfinite_observations(self):
        for bad in (math.nan, math.inf, -math.inf):
            values = self.x[:-1] + [bad]
            rows = list(zip(self.x, values))
            for func, args in ((bootstrap, (values,)), (tail, (values,)), (trades, (values,)),
                               (pbo, (rows,)), (spa, (rows,)), (spa, (self.rows, values))):
                with self.subTest(func=func.__name__, bad=bad, inputs=len(args)):
                    with self.assertRaises(ValueError):
                        func(*args)

    def test_pbo_candidate_permutation_and_units(self):
        point = pbo(self.rows)
        self.assertTrue(0 < point < 1)
        self.assertEqual(point, pbo([row[::-1] for row in self.rows]))
        self.assertEqual(point, pbo([tuple(4*v for v in row) for row in self.rows]))

    def test_spa_preserves_aligned_dates(self):
        counts = [15, 21, 32]
        result = spa(self.rows, self.control, n_trades=counts, **self.draws)
        self.assertEqual(set(result), {"spa", "reality_check"})
        self.assertTrue(all(0 < p < 1 for p in result.values()))
        self.assertEqual(result, spa([row[::-1] for row in self.rows], self.control,
                                     n_trades=counts[::-1], **self.draws))
        self.assertEqual(result, spa([tuple(4*v for v in row) for row in self.rows],
                                     [4*v for v in self.control], n_trades=counts, **self.draws))

    def test_return_ratios_preserve_scale(self):
        original = bootstrap(self.x, **self.draws)
        scaled = bootstrap([4*v for v in self.x], **self.draws)
        # Compound wealth and drawdown need not scale linearly.
        for name in ("sharpe", "sortino"):
            self.assertTrue(all(map(math.isfinite, original[name])))
            self.assertEqual(original[name], scaled[name])

    def test_tail_distribution_only(self):
        original = tail(self.x)
        reordered = tail(self.x[::-1])
        scaled = tail([4*v for v in self.x])
        # Underwater duration depends on chronology.
        for name in ("cvar95", "cvar99", "skewness", "excess_kurtosis"):
            self.assertEqual(original[name], reordered[name])
            factor = 4 if name.startswith("cvar") else 1
            self.assertEqual(factor * original[name], scaled[name])

    def test_trade_units(self):
        original = trades(self.x, **self.draws)
        scaled = trades([4*v for v in self.x], **self.draws)
        self.assertGreater(original["profit_factor"], 0)
        self.assertEqual(original["profit_factor"], scaled["profit_factor"])
        self.assertEqual(tuple(4*v for v in original["expectancy"]), scaled["expectancy"])

    def test_exact_seed_replay(self):
        def run(seed):
            options = dict(seed=seed, n_boot=64)
            values = (list(samples(16, **options)), bootstrap(self.x, **options),
                      spa(self.rows, self.control, n_trades=15, **options),
                      trades(self.x, **options))
            return [json.dumps(v, sort_keys=True, allow_nan=False) for v in values]

        first = run(596)
        other = run(597)
        self.assertEqual(first, run(596))
        for name, a, b in zip(("samples", "bootstrap", "spa", "trades"), first, other):
            with self.subTest(name=name):
                self.assertNotEqual(a, b)


class SyntheticBaseline(unittest.TestCase):
    def test_flat_family_and_empty_board(self):
        calendar = list(dates())
        curve = [dict(at=day, equity="10000") for day in calendar]
        rows = [dict(symbol=symbol, strategy_id="daily." + rule, status="SCORED",
                     fee_tier="taker25-slip5", oos_start=calendar[0], oos_end=calendar[-1],
                     turnover="15") for symbol in ("BTC/USD", "ETH/USD") for rule in RULES]
        board = dict(exact_curves_sha256=PIN, rows=rows)
        companion = [dict(row_index=i, curve=curve) for i in range(len(rows))]
        flat = "ZERO_VARIANCE"
        expected = dict(pbo=flat, family=flat, sma=flat, intervals=dict.fromkeys(RULES, flat))
        self.assertEqual(baseline(board, companion), {"BTC/USD": expected, "ETH/USD": expected})
        with self.assertRaises(ValueError):
            baseline(dict(exact_curves_sha256=PIN, rows=[]), [])

    def test_equivalent_fractional_marks(self):
        days = list(dates())[:3]

        def convert(values):
            return returns([dict(at=d, equity=v) for d, v in zip(days, values)], days)

        expected = [1/20000, -1/20001]
        self.assertEqual(convert(["10000", "20001/2", "10000"]), expected)
        self.assertEqual(convert(["10000", "60003/6", "30000/3"]), expected)
        for invalid in ("NaN", "Inf", "-Inf", "1/0"):
            with self.subTest(mark=invalid), self.assertRaises(ValueError):
                convert(["10000", invalid, "10000"])
        for short in ([], ["10000"]):
            with self.assertRaises(ValueError):
                convert(short)
