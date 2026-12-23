from fractions import Fraction as F
import unittest
from unittest.mock import patch

from research.campaigns import batch13_pullback_etf_robustness as m

b = m.b


def fixture(n=205):
    sessions = [1609718400+i*b.DAY for i in range(n)]
    sessions[201:] = [t+2*b.DAY for t in sessions[201:]]
    panel = {s: [dict(ts=t, c="100", o="100") for t in sessions] for s in b.b8.FUNDS}
    panel["SPY"][199]["c"] = "101"
    panel["QQQ"][199]["c"] = "97"
    panel["QQQ"][201]["o"] = "120"
    panel["QQQ"][202]["o"] = "90"
    return panel, tuple(range(sessions[0], sessions[-1]+b.DAY, b.DAY)), sessions


class Batch13(unittest.TestCase):
    def test_fill_and_session_lag(self):
        panel, dates, ts = fixture()
        normal, trades, _, eligible, _ = m.replay(panel, dates, 1, 0, 450)
        self.assertEqual(trades, ts[200:202])
        self.assertEqual(eligible, ts[200:-1])
        size = F(450*2000, 2001)
        self.assertEqual(normal[200:203], [size]*3)
        self.assertEqual(normal[-1], size*F(120, 100)*F(1999, 2000))
        delayed, trades, _, eligible, _ = m.replay(panel, dates, 1, 1, 450)
        self.assertEqual(trades, ts[201:203])
        self.assertEqual(eligible, ts[201:-1])
        self.assertEqual(delayed[:203], [450]*203)
        self.assertEqual(delayed[203], size)
        self.assertEqual(delayed[-1], size*F(90, 120)*F(1999, 2000))
        panel["QQQ"][200]["c"] = "80"
        changed = m.replay(panel, dates, 1, 1, 450)
        self.assertEqual(changed[0][:204], delayed[:204])
        self.assertNotEqual(changed[1], trades)

    def test_timeout_and_forced_close(self):
        panel, dates, ts = fixture(224)
        for i in range(200, len(ts)):
            panel["QQQ"][i]["c"] = str(290-i)
        for lag in (0, 1):
            trades = m.replay(panel, dates, 2, lag, 450)[1]
            self.assertEqual(trades, [ts[200+lag], ts[220+lag]])
        small, dates, ts = fixture(203)
        self.assertEqual(m.replay(small, dates, 3, 1, 450)[1], ts[201:])

    def test_no_pending_and_no_pre_warmup(self):
        panel, dates, ts = fixture()
        self.assertEqual(m.replay(panel, dates[203:], 2, 1, 450)[1], [])
        panel["SPY"][198]["c"] = "102"
        panel["QQQ"][198]["c"] = "80"
        self.assertEqual(m.replay(panel, dates, 2, 0, 450)[1][0], ts[200])

    def test_floor_and_diagnostic(self):
        macro, _, ts = fixture()
        dates = tuple(range(ts[199], ts[-1]+b.DAY, b.DAY))
        spot = {s: [dict(ts=t, o="1", c="1") for t in dates] for s in b.b7.PAIR}
        for stress in (1, 2, 3):
            leads, result = m.diagnostic(macro, dict.fromkeys(b.VENUES, spot), dates, stress)
            self.assertEqual(result["refused_dates"], [b.iso(ts[200])])
            self.assertEqual(F(result["pullback_notional_usd"]), F(200000, 2000+stress))
            for v, row in result["venues"].items():
                self.assertEqual(row["blend_sides"], [0, 0, 0])
                self.assertEqual(leads[v], [500]*len(dates))
                self.assertEqual(row["exact_delta_pp"], {"net": "0", "max_dd": "0"})

    def test_annual_bridge(self):
        dates = [1640908800+i*b.DAY for i in range(4)]
        marks = list(map(F, (500, 425, 400, 550)))
        years = m.annual(marks, dates, dates[1:3], dates[1:], b.audit(marks, dates))
        self.assertEqual(years["2022"]["exact"], {"net": "1/10", "max_dd": "1/5"})
        self.assertEqual(years["2022"]["sides"], 2)
        self.assertEqual(years["2022"]["hard"], 1)
        self.assertEqual(years["2022"]["peak"], 1)

    def test_fail_closed(self):
        panel, dates, _ = fixture()
        panel["QQQ"][201]["o"] = "1"
        with self.assertRaisesRegex(ValueError, "exit"):
            m.replay(panel, dates, 1, 0, 450)
        panel["SPY"].pop()
        with self.assertRaisesRegex(ValueError, "alignment"):
            m.replay(panel, dates, 1, 0, 450)
        with patch.object(m.prior, "inputs", side_effect=ValueError("pin")), \
                patch.object(m, "diagnostic") as score:
            with self.assertRaisesRegex(ValueError, "pin"):
                m.run()
            score.assert_not_called()
