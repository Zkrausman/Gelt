"""Synthetic clock, execution and rejection checks. No cache reads."""
from datetime import date
from fractions import Fraction as F
import socket
import unittest
from unittest.mock import patch

from research.campaigns import batch16_joint_downside_etf_trainval as m

DAY = m.b.DAY


def stamp(text):
    return (date.fromisoformat(text)-date(1970, 1, 1)).days*DAY


class Joint(unittest.TestCase):
    def setUp(self):
        for name in ("socket", "create_connection", "getaddrinfo"):
            self.enterContext(patch.object(socket, name, side_effect=AssertionError("offline")))
        # Friday is the first completed session. The next open is Monday.
        friday = stamp("2024-03-01")
        self.calendar = [friday+i*DAY for i in range(-120, 0)] + [
            friday, friday+3*DAY, friday+4*DAY, friday+5*DAY]
        self.dates = tuple(range(self.calendar[0], self.calendar[-1]+DAY, DAY))
        self.returns = dict.fromkeys(self.dates[1:], F(0))
        self.returns[friday+2*DAY] = F(-1, 10)
        self.closes = {s: [F(100)]*124 for s in m.b.b8.FUNDS}
        self.closes["SPY"][120] = F(110)

    def pick(self, held=None):
        return m.select(self.calendar, self.closes, self.returns, 121, held)

    def test_join_prior_utc_and_friday_close_only(self):
        monday = self.calendar[121]
        self.assertEqual(self.pick(), "SPY")
        self.returns[monday] = F(-9, 10)
        self.returns[monday+DAY] = F(100)
        for prices in self.closes.values():
            prices[121:] = [F(1), F(999), F(1)]
        self.assertEqual(self.pick(), "SPY")
        self.returns[monday-DAY] = F(0)
        self.returns[monday-3*DAY] = F(-1, 10)
        self.assertIsNone(self.pick())
        del self.returns[self.calendar[62]-DAY]
        with self.assertRaisesRegex(ValueError, "missing paired"):
            self.pick()

    def test_exact_score_and_lookback(self):
        self.assertEqual(m.downside([F(-1, 10)] + [F(0)]*59, [F(0)]*60), F(81, 40000*60))
        self.returns[self.calendar[61]-DAY] = F(-1)
        self.assertEqual(self.pick(), "SPY")
        self.closes["SPY"][0] = F(110)
        self.assertIsNone(self.pick("SPY"))
        with self.assertRaises(ValueError):
            m.downside([F(0)]*59, [F(0)]*59)

    def test_incumbent_and_cash_ties(self):
        self.closes["GLD"] = self.closes["SPY"][:]
        self.assertEqual(self.pick(), "GLD")
        self.assertEqual(self.pick("SPY"), "SPY")
        self.returns[self.calendar[121]-DAY] = F(0)
        self.assertIsNone(self.pick())
        self.assertEqual(self.pick("GLD"), "GLD")

    def test_monthly_fill_lag_and_exact_terminal_cash(self):
        macro = {s: [dict(ts=t, o="100", c=str(v)) for t, v in zip(self.calendar, values, strict=True)]
                 for s, values in self.closes.items()}
        macro["SPY"][122]["o"] = "110"
        macro["SPY"][123]["o"] = "120"
        rate = F(1, 1000)
        for lag in (0, 1):
            i = 121+lag
            self.assertEqual(m.monthly(self.calendar, self.closes, self.returns, self.dates[0], lag),
                             {self.calendar[i]: "SPY"})
            marks, sides, fees, decisions = m.joint(macro, self.calendar, self.closes,
                                                     self.returns, self.dates, 2, lag)
            size = F(225)/(1+rate)
            exit_value = size*120/(110 if lag else 100)
            self.assertEqual((sides, decisions), (2, 1))
            self.assertEqual(marks[self.dates.index(self.calendar[i])-1], 225)
            self.assertEqual(marks[self.dates.index(self.calendar[i])], size)
            self.assertEqual(F(fees), (size+exit_value)*rate)
            self.assertEqual(marks[-1], exit_value*(1-rate))
            self.assertEqual(marks[-1]+F(fees), 225+exit_value-size)
            self.assertTrue(all(type(x) is F for x in marks))

    def test_crypto_daily_return_after_fees(self):
        dates = self.dates[:3]
        asset = "BTC/USD"
        panel = {asset: [dict(o="100", c="100"), dict(o="100", c="110"), dict(o="120", c="1")]}
        size = F(225)/(1+F(15, 10000))
        marks = [F(225), size, size*F(6, 5)*(1-F(25, 10000))]
        held = [None, asset, None]
        returns = m.crypto_returns(panel, dates, marks, held, 1)
        self.assertEqual(returns[dates[1]], size*F(11, 10)/225-1)
        self.assertEqual(returns[dates[2]], marks[2]/(size*F(11, 10))-1)
        marks[1] += 1
        with self.assertRaisesRegex(ValueError, "reconciliation"):
            m.crypto_returns(panel, dates, marks, held, 1)

    def test_breaker_and_strict_shortfall(self):
        row = dict(net="0", max_dd="1/10", hard=dict(count=0), peak=dict(count=0),
                   etf_entries=1, crypto_entries=1)
        lead = dict(row, net="1/20")
        self.assertEqual(m.reject(row, lead, 2, 0), [])
        lead["net"] = "51/1000"
        self.assertEqual(m.reject(row, lead, 1, 0), ["return_shortfall"])
        self.assertFalse(m.reject(dict(row, max_dd="9/100"), lead, 2, 1))
        self.assertEqual(m.reject(dict(row, etf_entries=0), row, 1, 0), ["unfunded"])
        audit = m.b.audit([F(500), F(425)], self.dates[:2])
        at_limit = dict(row, **{k: audit[k] for k in ("hard", "peak")}, max_dd=audit["exact"]["max_dd"])
        self.assertEqual(m.reject(at_limit, row, 1, 1), ["drawdown", "breaker"])
        self.assertEqual(m.reject(at_limit, row, 2, 0), ["drawdown", "breaker"])


if __name__ == "__main__":
    unittest.main()
