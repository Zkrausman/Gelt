from fractions import Fraction as F
import unittest
from unittest.mock import patch

from research.campaigns import batch9_barbell_500_trainval as b


def panel():
    rows = {s: [dict(ts=t, o="100", c="100") for t in b.DATES[:60]] for s in b.b7.PAIR}
    rows["BTC/USD"][55]["c"] = "101"
    rows["BTC/USD"][56].update(o="200", c="99")
    return rows


class Batch9(unittest.TestCase):
    def test_breaker_transitions(self):
        marks = list(map(F, [500, 425, 420, 600, 510, 425, 500]))
        r = b.audit(marks, b.DATES[:7])
        self.assertEqual(r["hard"], dict(count=2, dates=["2023-03-06", "2023-03-10"]))
        self.assertEqual(r["peak"], dict(count=2, dates=["2023-03-06", "2023-03-09"]))
        self.assertEqual(r["exact"]["dd30"], "7/24")
        self.assertEqual(b.losses([F(500)]+[F(450)]*31, 30)[-2:], [F(1, 10), 0])

    def test_deadband_and_entry_floor(self):
        for floor, band in ((100, 25), (150, 50)):
            self.assertEqual(b.b7.buy(F(band), 450, F(0), 0, band), 0)
            self.assertEqual(b.b7.buy(F(floor), 450, F(1, 10000), floor, band), 0)
            self.assertEqual(b.b7.buy(F(floor), 450, F(0), floor, band), floor)

    def test_causal_fill_and_conservation(self):
        marks, held, sides, fees = b.sleeve(panel(), 225, 1, True, b.DATES[:60])
        self.assertEqual(held[:56], [None]*56)
        self.assertEqual(held[56:58], ["BTC/USD", None])
        size = F(2250000, 10015)
        self.assertEqual(marks[56], size)
        self.assertEqual(sides, 2)
        self.assertEqual(marks[-1], size/2 * F(9975, 10000))
        self.assertEqual(marks[-1]+fees+size/2, 225)
        self.assertTrue(all(type(x) is F for x in marks))

    def test_dust_and_gap(self):
        bars = panel()
        bars["BTC/USD"][57]["o"] = "1"
        with self.assertRaisesRegex(ValueError, "dust"):
            b.sleeve(bars, 225, 1, True, b.DATES[:60])
        bars["ETH/USD"].pop()
        with self.assertRaisesRegex(ValueError, "unaligned"):
            b.sleeve(bars, 225, 1, True, b.DATES[:60])

    def test_etf_anchor_weekend_and_terminal(self):
        ts = 1609718400
        dates = [ts+i*b.DAY for i in range(4)]
        bars = {s: [dict(ts=dates[i], o="100", c="100") for i in (0, 2, 3)]
                for s in b.b8.FUNDS}
        with patch.object(b.b8, "choose", side_effect=["QQQ", "QQQ"]) as choose:
            marks, held, sides, fees = b.sleeve(bars, 225, 1, False, dates)
        self.assertEqual([c.args[2] for c in choose.call_args_list], [0, 1])
        self.assertEqual(held, ["QQQ"]*3+[None])
        self.assertEqual(marks[0], marks[1])
        self.assertEqual(sides, 2)
        self.assertEqual(marks[-1]+fees, 225)

    def test_pin_and_holdout_rejection(self):
        m = {"holdout_materialized": False}
        b.verify(m, b.identity(m), False)
        with self.assertRaises(ValueError):
            b.verify(m, "0"*64, False)
        for bad in ({}, {"holdout_materialized": True}, {"holdout_materialized": 0}):
            with self.assertRaises(ValueError):
                b.verify(bad, b.identity(bad), False)
        m["holdout_materialized"] = True
        with self.assertRaises(ValueError):
            b.verify(m, b.identity(m), True)
        with patch.object(b.b8, "preflight", side_effect=ValueError("pin")), \
                patch.object(b.b8, "macro") as decode:
            with self.assertRaises(ValueError):
                b.inputs()
            decode.assert_not_called()

    def test_exact_moments_and_concordance(self):
        a = [F(i, i+1) for i in range(161)]
        z = [F(0)]*161
        self.assertEqual(b.correlation(a, a), b.SCALE)
        self.assertEqual(b.correlation(a, [-x for x in a]), -b.SCALE)
        self.assertIsNone(b.correlation(a, z))
        slot = (a, ["BTC"]*10+[None]*152, 16)
        other = (a, ["BTC"]*8+["ETH"]*2+[None]*152, 16)
        self.assertTrue(b.compare(slot, other, [(a, a)]*3)["concordant"])
        self.assertFalse(b.compare(slot, other, [(a, a)]*2+[(a, z)])["concordant"])
