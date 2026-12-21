import json
import math
import random
import unittest

from research.stats.baseline import dates, returns
from research.stats.bootstrap import bootstrap, samples
from research.stats.pbo import pbo
from research.stats.spa import spa
from research.stats.tail import tail, trades


class Validation(unittest.TestCase):
    def test_frozen_campaign(self):
        rng = random.Random(552)
        matrix = [[rng.gauss(0, .005) for _ in range(12)] for _ in range(800)]
        self.assertGreaterEqual(pbo(matrix), .35)
        self.assertGreater(spa(matrix, n_trades=800)["spa"], .10)
        for row in matrix:
            row[0] += .002
        self.assertLessEqual(pbo(matrix), .10)
        self.assertLess(spa(matrix, n_trades=800)["spa"], .05)

    def test_stationary(self):
        self.assertEqual(list(samples(8, seed=1, mean_block_len=3, n_boot=2)),
                         [[2, 3, 4, 1, 2, 3, 4, 5], [1, 2, 3, 4, 5, 6, 7, 3]])
        x = [.1, -.2] * 80
        result = bootstrap(x, n_boot=50)
        self.assertAlmostEqual(result["net_return"][0], .88**80 - 1)
        self.assertAlmostEqual(result["sharpe"][0], -.05 * math.sqrt(365 * 159 / 160) / .15)
        self.assertAlmostEqual(result["sortino"][0], -.05 * math.sqrt(365 / .02))
        self.assertAlmostEqual(result["max_drawdown"][0], 1 - .88**80 / 1.1)
        self.assertAlmostEqual(result["calmar"][0], (.88**182.5 - 1) / (1 - .88**80 / 1.1))
        self.assertEqual(bootstrap([0, .01]*80, n_boot=10)["sortino"], (None, None, None))
        self.assertEqual(bootstrap([-.5]+[0]*159, n_boot=10)["ulcer_index"][0], .5)

    def test_symmetric_splits(self):
        x = [[.01, 0]]*80 + [[0, .01]]*80
        self.assertEqual(pbo(x, 2), 1)
        self.assertEqual(pbo([[v, -v] for v in [.02, -.01]*80]), 0)
        self.assertEqual(pbo([[v, v] for v in [.02, -.01]*80]), 1)
        self.assertEqual(pbo(x, 10), "INSUFFICIENT_SAMPLES")
        with self.assertRaises(ValueError):
            pbo(x, 3)

    def test_control_and_shared_draws(self):
        x = [.02, -.01]*80
        matrix = list(zip(x))
        result = spa(matrix, n_trades=160, n_boot=80)
        self.assertEqual(result, spa(list(zip(x, x)), n_trades=[160, 160], n_boot=80))
        self.assertEqual(spa(matrix, x), "ZERO_VARIANCE")
        self.assertEqual(spa(matrix, [v - .001 for v in x]), "ZERO_VARIANCE")
        self.assertEqual(spa(matrix, [.03]*160, n_trades=160, n_boot=80), dict(spa=1., reality_check=1.))
        with self.assertRaises(ValueError):
            spa(matrix, x[:-1])

    def test_trade_evidence(self):
        matrix = [[v] for v in [.01, .02]*80]
        self.assertEqual(spa(matrix), "INSUFFICIENT_SAMPLES")
        self.assertEqual(spa(matrix, n_trades=1), "INSUFFICIENT_SAMPLES")
        self.assertEqual(spa(matrix, n_trades=True), "INSUFFICIENT_SAMPLES")
        self.assertEqual(spa([r*2 for r in matrix], n_trades=[20, 14]), "INSUFFICIENT_SAMPLES")
        self.assertIn("spa", spa(matrix, n_trades=15, n_boot=30))

    def test_limitations(self):
        for n, status in [(159, "INSUFFICIENT_SAMPLES"), (160, "ZERO_VARIANCE")]:
            for func in bootstrap, tail:
                self.assertEqual(func([.001]*n), status)
            for func in spa, pbo:
                self.assertEqual(func([[.001, 0]]*n), status)
        self.assertEqual(trades([1, -1]*7), "INSUFFICIENT_SAMPLES")
        self.assertEqual(trades([1]*15), "ZERO_VARIANCE")
        with self.assertRaises(ValueError):
            spa([[1], [1, 2]])
        with self.assertRaises(ValueError):
            bootstrap([math.nan]*160)

    def test_tail(self):
        stats = tail([-.2, -.1] + [0]*158)
        self.assertAlmostEqual(stats["cvar95"], .3 / 8)
        self.assertAlmostEqual(stats["cvar99"], .26 / 1.6)
        self.assertEqual(stats["duration_days"]["max"], 160)
        stats = tail([-.5, 1.]*80)
        self.assertEqual(stats["duration_days"], dict(p50=1, p90=1, max=1))
        self.assertAlmostEqual(stats["skewness"], 0)
        self.assertAlmostEqual(stats["excess_kurtosis"], -2)
        result = trades([4, -2]*8)
        self.assertEqual(result["profit_factor"], 2)
        point, low, high = result["expectancy"]
        self.assertEqual(point, 1)
        self.assertLess(low, point)
        self.assertGreater(high, point)

    def test_calendar(self):
        calendar = list(dates())
        self.assertEqual(len(calendar), 1816)
        curve = [dict(at=calendar[0], equity="10000"), dict(at=calendar[1], equity="19001/2")]
        self.assertEqual(returns(curve, calendar[:2]), [-999/20000])
        with self.assertRaises(ValueError):
            returns(curve, calendar[1:3])

    def test_repeat(self):
        def run():
            x = [.02, -.01, 0]*60
            matrix = list(zip(x, reversed(x)))
            return json.dumps([bootstrap(x, n_boot=50), spa(matrix, n_trades=160, n_boot=50),
                               pbo(matrix), tail(x), trades(x, n_boot=50)], allow_nan=False)
        self.assertEqual(run(), run())
