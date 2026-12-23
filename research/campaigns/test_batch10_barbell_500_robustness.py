from fractions import Fraction as F
import unittest
from unittest.mock import patch

from research.campaigns import batch10_barbell_500_robustness as audit

b = audit.b


def funds():
    history = [1609718400+i*b.DAY for i in range(125)]
    dates = b.DATES[1:13]
    sessions = history + [t for i, t in enumerate(dates) if i not in (5, 6)]
    bars = {s: [dict(ts=t, o="100", c="100") for t in sessions] for s in b.b8.FUNDS}
    for bar in bars["GLD"][124:]:
        bar["c"] = "120"
    return bars, dates


class Robustness(unittest.TestCase):
    def test_five_phases(self):
        panel, dates = funds()
        for phase in audit.PHASES:
            result = audit.replay(panel, 1, False, phase, dates=dates)
            self.assertEqual(result[1].index("GLD"), phase)
            self.assertEqual(result[2], 2)
            self.assertEqual(result[0][-1]+result[3], 225)
            if phase == 0:
                self.assertEqual(result, b.sleeve(panel, 225, 1, False, dates))

    def test_lag_skips_weekend_and_keeps_decision(self):
        panel, dates = funds()
        panel["GLD"][129]["c"] = "1"
        panel["GLD"][130]["o"] = "200"
        marks, held, sides, fees = audit.replay(panel, 1, False, 4, 1, dates)
        self.assertEqual(held[:8], [None]*7+["GLD"])
        self.assertEqual(sides, 2)
        self.assertEqual(marks[7], F(2250000, 10005))
        self.assertEqual(marks[-1]+fees+marks[7]/2, 225)

    def test_crypto_lag_and_exact_exit(self):
        dates = b.DATES[:61]
        panel = {s: [dict(ts=t, o="100", c="100") for t in dates] for s in b.b7.PAIR}
        panel["BTC/USD"][55]["c"] = "110"
        panel["BTC/USD"][56]["c"] = "90"
        panel["BTC/USD"][57]["o"] = "150"
        regular = audit.replay(panel, 2, True, dates=dates)
        self.assertEqual(regular, b.sleeve(panel, 225, 2, True, dates))
        marks, held, sides, fees = audit.replay(panel, 2, True, lag=1, dates=dates)
        self.assertEqual(regular[1][56:59], ["BTC/USD", None, None])
        self.assertEqual(held[56:59], [None, "BTC/USD", None])
        self.assertEqual(sides, 2)
        self.assertEqual(marks[-1]+fees+marks[57]/3, 225)
        panel["BTC/USD"][58]["o"] = "1"
        with self.assertRaisesRegex(ValueError, "invalid exit"):
            audit.replay(panel, 2, True, lag=1, dates=dates)

    def test_year_linkage(self):
        dates = [b.DATES[0], 1703980800, 1704067200, 1735603200, 1735689600]
        a = list(map(F, [225, 250, 260, 220, 270]))
        c = list(map(F, [225, 230, 220, 260, 265]))
        years = audit.attribution(a, c, [2*x for x in a], [2*x for x in c], dates)
        self.assertEqual(years["2023"]["exact"]["combined"], "3/50")
        self.assertEqual(years["2024"]["exact"]["etf"], "-6/55")
        self.assertEqual(years["2024"]["correlation"]["display"], "-1.000000")
        self.assertEqual(years["2025"]["exact"]["combined"], "11/106")
        self.assertIsNone(years["2025"]["correlation"])

    def test_exact_correlation(self):
        r = audit.pearson([F(1), F(2), F(3)], [F(1), F(1), F(3)])
        self.assertEqual(F(int(r["square_num"], 16), int(r["square_den"], 16)), F(3, 4))
        self.assertEqual(r["display"], "0.866025")

    def test_reject_pin_and_holdout_before_decoding(self):
        with patch.object(b.b8, "preflight", return_value=[(None, {})]*3), \
                patch.object(b.b8, "macro") as decode:
            with self.assertRaisesRegex(ValueError, "pin"):
                audit.campaign()
            decode.assert_not_called()
        for legacy in (True, False):
            m = {"holdout_materialized": True}
            with self.assertRaisesRegex(ValueError, "holdout"):
                b.verify(m, b.identity(m), legacy)
