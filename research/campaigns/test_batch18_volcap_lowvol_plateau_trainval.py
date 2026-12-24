"""Offline synthetic regressions for Batch 18."""
from fractions import Fraction as F
from itertools import product
import unittest
from unittest.mock import patch

from research.campaigns import batch18_volcap_lowvol_plateau_trainval as c

b = c.b


class Plateau(unittest.TestCase):
    def test_cutoff_before_scoring(self):
        dates = b.DATES
        macro = {s: [{"ts": t} for t in dates] for s in b.b8.FUNDS}
        panels = {v: {s: [{"ts": t} for t in dates] for s in b.b7.PAIR} for v in b.VENUES}
        with patch.object(b.b8, "SESSION_PIN", b.identity(list(dates))):
            self.assertEqual(c.aligned(macro, panels), dates)
            for rows in (macro["SPY"], macro["GLD"], panels["alpaca"]["ETH/USD"],
                         panels["coinbase"]["BTC/USD"]):
                rows.append({"ts": b.END})
                with self.assertRaisesRegex(ValueError, "cutoff"):
                    c.campaign(macro, panels)
                rows.pop()
        with self.assertRaises(ValueError):
            list(c.windows(dates+(b.END,)))
        with self.assertRaises(ValueError):
            list(c.windows(dates[:10]+dates[11:]))

    def test_calendar_boundaries_and_leap_day(self):
        bounds = list(c.windows(b.DATES))
        pairs = [(b.iso(b.DATES[i]), b.iso(b.DATES[j])) for i, j in bounds]
        self.assertEqual(pairs[0], ("2023-03-05", "2023-09-05"))
        self.assertIn(("2023-08-31", "2024-02-29"), pairs)
        self.assertIn(("2024-08-31", "2025-02-28"), pairs)
        self.assertEqual(pairs[-1], ("2025-03-10", "2025-09-10"))
        self.assertEqual([i for i, _ in bounds], list(range(737)))

    def test_window_local_peak_absolute_floor_and_ties(self):
        path = list(map(F, [900, 500, 425, 420, 500, 425, 420, 900]))
        result = c.rolling(path, [(1, 3), (4, 6), (1, 6)])
        self.assertEqual(result["rows"][0], ["-16.000000", "16.000000", 1, 1])
        self.assertEqual(result["rows"][2][-2:], [2, 2])
        self.assertEqual((result["worst_dd"], result["worst_net"]), (0, 0))
        self.assertEqual(c.stats(path[2:4])[2:], (1, 0))
        self.assertFalse(c.safe(c.stats([F(600), F(510)])))
        self.assertTrue(c.safe(c.stats([F(600), F(510)+F(1, 10**20)])))
        self.assertFalse(c.safe(c.stats([F(426), F(425)])))

    def test_cartesian_grid(self):
        expected = {(((11*n, 4*n), cap), (gain, vol))
                    for n, cap, gain, vol in product((4, 5, 6), (320, 400, 480),
                                                     (96, 120, 144), (16, 20, 24))}
        self.assertEqual(set(c.GRID), expected)
        self.assertEqual(len(c.GRID), 81)
        self.assertEqual(c.GRID.count((((55, 20), 400), (120, 20))), 1)

    def test_variance_uses_completed_returns(self):
        values = [F(100), F(104), F(104)*F(96, 100), F(300)]
        self.assertEqual(c.variance(values, 3, 2), F(4, 100)**2)
        values[-1] *= 3
        self.assertEqual(c.variance(values, 3, 2), F(4, 100)**2)

    def test_fraction_conservation_both_lags(self):
        dates = b.DATES[:65]
        panel = {symbol: [{"ts": t, "o": 100, "c": 101 if i == 55 else 100}
                          for i, t in enumerate(dates)] for symbol in b.b7.PAIR}
        plan = c.signals(panel, dates, c.CENTER[0])
        self.assertEqual(plan[dates[56]], "BTC/USD")
        for lag in (0, 1):
            spot, trips, fees, _, refused, dust = c.previous.replay(panel, dates, plan, 2, lag)
            self.assertEqual((trips, refused, dust), (1, 0, 0))
            self.assertEqual(spot[55+lag], 225)
            self.assertEqual(spot[56+lag], 225/(1+F(30, 10000)))
            account = c.crypto.delayed.account([F(225)]*len(dates), spot)
            self.assertTrue(all(isinstance(x, F) for x in account))
            self.assertEqual(account[-1]+fees, 500)
            self.assertEqual(c.stats(account)[:2], (-fees/500, fees/500))


if __name__ == "__main__":
    unittest.main()
