"""Synthetic Batch 17 regressions. No lake access."""
from fractions import Fraction as F
from itertools import product
import unittest
from unittest.mock import patch

from research.campaigns import batch17_decorrelation_volcap_trainval as c

b = c.b


class Bench(unittest.TestCase):
    def test_exact_radical_comparison(self):
        values = [F(i, 4) for i in range(-4, 5)]
        for a, d, e, f in product(values, repeat=4):
            encoded = [x*abs(x) for x in (a, d, e, f)]
            self.assertEqual(c.compare(encoded[:2], encoded[2:]), c.sign(a+d-e-f))
        self.assertEqual(c.compare((F(1, 2), F(1, 2)), (F(1), F(1, 6))), 1)

    def test_correlations_threshold_and_ties(self):
        x = list(map(F, range(20)))
        self.assertEqual(c.rho(x, x), 1)
        self.assertEqual(c.rho(x, x[::-1]), -1)
        self.assertIsNone(c.rho(x, [F(3)]*20))
        with self.assertRaises(ValueError):
            c.rho(x[:-1], x)
        self.assertIsNone(c.pick({"ETH": (None, 1), "BTC": (F(0), F(1, 100))}))
        self.assertEqual(c.pick({"ETH": (F(0), F(1, 100)+F(1, 10**90))}), "ETH")
        self.assertEqual(c.pick({"ETH": (F(0), F(1, 4)), "BTC": (-F(1, 4), F(0))}), "BTC")
        self.assertEqual(c.pick({"ETH": (-1, 0), "BTC": (0, F(1, 4))}), "ETH")

    def test_session_close_alignment_and_five_session_shift(self):
        dates = b.DATES[:60]
        sessions = [t for i, t in enumerate(dates) if i % 7 in range(1, 6)]
        spy = {t: F(100+i*i) for i, t in enumerate(sessions)}
        values = {t: F(100+i) for i, t in enumerate(dates)}
        friday = sessions[29]
        del spy[friday]  # holiday, Thursday is the last completed session
        self.assertEqual(c.matched(spy, {"BTC": values}, sessions[24]), (None, None))
        with patch.object(c, "rho", wraps=c.rho) as rho:
            expected = c.matched(spy, {"BTC": values}, friday)
            keys = sessions[3:29]
            x, y = [b.returns([v[t] for t in keys]) for v in (values, spy)]
            self.assertEqual(rho.call_args_list[0].args, (x[5:], y[5:]))
            self.assertEqual(rho.call_args_list[1].args, (x[:20], y[:20]))
        for t in dates:
            if t >= friday or t not in spy:
                values[t] *= 100
            if t > friday and t in spy:
                spy[t] *= 99
        self.assertEqual(c.matched(spy, {"BTC": values}, friday), expected)

    def test_friday_schedule(self):
        dates = c.fridays(b.DATES)
        self.assertEqual(b.iso(dates[0]), "2023-03-10")
        self.assertEqual(len(dates), 64)
        for i, t in enumerate(dates):
            self.assertEqual((t-dates[0]) % (14*b.DAY), 0)
            self.assertLessEqual(sum(t <= u < t+365*b.DAY for u in dates), 26)
            if i:
                self.assertEqual(t-dates[i-1], (28 if i % 26 == 0 else 14)*b.DAY)

    def test_delayed_switch_conservation_and_terminal_exit(self):
        dates = b.DATES[:7]
        panel = {"BTC": [{"o": x} for x in (1, 10, 20, 30, 40, 50, 60)],
                 "ETH": [{"o": 2}]*7}
        signals = {dates[1]: "BTC", dates[3]: "ETH"}
        for lag in (0, 1):
            marks, n, fees, mean, refused, dust = c.replay(panel, dates, signals, 2, lag)
            buy, sell = F(3, 1000), F(5, 1000)
            size = 225/(1+buy)
            sale = size*F(3+lag, 1+lag)
            self.assertEqual(marks[:1+lag], [225]*(1+lag))
            self.assertEqual(marks[1+lag], size)
            self.assertEqual((n, refused, dust), (2, 0, 0))
            self.assertEqual(fees, 2*size*buy+(sale+size)*sell)
            self.assertEqual(marks[-1]+fees, 225+sale-size)
            self.assertEqual(mean, 5000*((sale+size)*(1-sell)/225-2))
            self.assertTrue(all(isinstance(x, F) for x in marks))

    def test_dust_exit_finishes_diagnostic_but_fails_screen(self):
        dates = b.DATES[:3]
        panel = {"BTC": [{"o": x} for x in (100, 100, 1)]}
        marks, trips, fees, _, _, dust = c.replay(panel, dates, {dates[0]: "BTC"}, 1, 0)
        self.assertEqual((trips, dust), (1, 1))
        gross = marks[0]/100
        self.assertEqual(marks[-1], gross*(1-F(25, 10000)))
        self.assertEqual(marks[-1]+fees, 225-marks[0]+gross)
        clean = b.audit([F(500), F(500)], dates[:2])
        self.assertFalse(c.passes(dict(dust_exits=dust, account=clean, expectancy_ok=True)))

    def test_floor_and_breakers(self):
        dates = b.DATES[:5]
        panel = {"BTC": [{"o": x} for x in (2, 2, 1, 1, 1)]}
        signals = {dates[1]: "BTC", dates[2]: None, dates[3]: "BTC"}
        marks, n, _, _, refused, _ = c.replay(panel, dates, signals, 1, 0)
        self.assertEqual((n, refused), (1, 1))
        self.assertEqual(marks[-1], marks[2])
        self.assertFalse(c.clear(b.audit([F(500), F(425)], dates[:2])))
        self.assertFalse(c.clear(b.audit([F(500), F(600), F(510)], dates[:3])))
        self.assertTrue(c.clear(b.audit([F(500), F(426)], dates[:2])))


if __name__ == "__main__":
    unittest.main()
