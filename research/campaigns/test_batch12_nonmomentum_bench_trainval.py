from fractions import Fraction as F
import json
import unittest
from unittest.mock import patch

from research.campaigns import batch12_nonmomentum_bench_trainval as m

b = m.b


def crypto(dates):
    panel = {s: [dict(ts=t, o="90", h="90", l="90", c="90") for t in dates]
             for s in b.b7.PAIR}
    rows = panel["BTC/USD"]
    for i in range(180, min(200, len(dates))):
        rows[i].update(o="125", h="125", l="125", c="125")
    rows[199].update(o="110", c="110", l="110")
    for row in rows[200:]:
        row.update(o="100", h="100", l="100", c="100")
    return panel


class Batch12(unittest.TestCase):
    def test_pullback_threshold_and_timeout(self):
        c = {s: [F(100)]*221 for s in b.b8.FUNDS}
        c["SMH"][199] = c["QQQ"][199] = F(97)
        self.assertIsNone(m.target(m.PULL, c, {}, 200, None, -1))
        c["SPY"][199] = F(101)
        c["XLE"][200] = F(1)
        self.assertEqual(m.target(m.PULL, c, {}, 200, None, -1), "QQQ")
        c["SMH"][199] = F(96)
        self.assertEqual(m.target(m.PULL, c, {}, 200, None, -1), "SMH")
        self.assertIsNone(m.target(m.PULL, c, {}, 201, "QQQ", 200))
        c["QQQ"][218:220] = [F(90), F(89)]
        self.assertEqual(m.target(m.PULL, c, {}, 219, "QQQ", 200), "QQQ")
        self.assertIsNone(m.target(m.PULL, c, {}, 220, "QQQ", 200))

    def test_haven_strict_and_rotation(self):
        c = {s: [F(100)]*100 for s in b.b8.FUNDS}
        c["GLD"][99] = F(101)
        self.assertIsNone(m.target(m.HAVEN, c, {}, 100, "GLD", 98))
        c["SPY"][99] = F(99)
        self.assertEqual(m.target(m.HAVEN, c, {}, 100, None, -1), "GLD")
        c["TLT"][99] = F(102)
        self.assertEqual(m.target(m.HAVEN, c, {}, 100, "GLD", 98), "TLT")
        c["GLD"][99] = c["TLT"][99] = F(100)
        self.assertIsNone(m.target(m.HAVEN, c, {}, 100, None, -1))

    def test_crypto_rank_and_exit(self):
        c = {s: [F(90)]*199+[F(110)] for s in b.b7.PAIR}
        h = {s: [F(125)]*200 for s in c}
        self.assertIsNone(m.target(m.DIP, c, h, 199, None, -1))
        self.assertEqual(m.target(m.DIP, c, h, 200, None, -1), "BTC/USD")
        h["ETH/USD"][-1] = F(130)
        self.assertEqual(m.target(m.DIP, c, h, 200, None, -1), "ETH/USD")
        c["ETH/USD"][-1] = F(89)
        c["BTC/USD"][-1] = F(126)
        self.assertIsNone(m.target(m.DIP, c, h, 200, None, -1))
        self.assertIsNone(m.target(m.DIP, c, h, 200, "BTC/USD", 199))

    def test_stop_and_open_marks(self):
        dates = b.DATES[:203]
        for intraday, fill in ((True, 88), (False, 80)):
            panel = crypto(dates)
            rows = panel["BTC/USD"]
            if intraday:
                rows[200]["l"] = "88"
            else:
                rows[201].update(o="80", l="80")
            marks, held, info = m.replay(panel, m.DIP, 2, 450, dates)
            size = F(450000, 1003)
            self.assertEqual(marks[200], size)
            self.assertEqual(held, [None]*200+["BTC/USD", None, None])
            self.assertEqual(info["stop_dates"], [b.iso(dates[200 if intraday else 201])])
            self.assertEqual(marks[201], size*F(fill, 100)*F(995, 1000))
            self.assertEqual(marks[-1], marks[201])
            self.assertEqual(info["sides"], 2)
            self.assertFalse(info["expectancy_ok"])

    def test_floor_dust_and_alignment(self):
        dates = b.DATES[:204]
        panel = crypto(dates)
        marks, _, info = m.replay(panel, m.DIP, 2, 150, dates)
        self.assertEqual(marks, [150]*len(dates))
        self.assertEqual(info["sides"], 0)
        panel["BTC/USD"][201]["o"] = "1"
        with self.assertRaisesRegex(ValueError, "dust"):
            m.replay(panel, m.DIP, 2, 450, dates)
        panel["ETH/USD"].pop()
        with self.assertRaisesRegex(ValueError, "panel"):
            m.replay(panel, m.DIP, 2, 450, dates)

    def test_diagnostic_and_guard(self):
        dates = b.DATES[:204]
        panel = crypto(dates)
        macro = {s: [dict(ts=t, o="100", c="100") for t in (1609718400, *dates)]
                 for s in b.b8.FUNDS}
        lead = b.audit([F(500)]*(len(dates)-1)+[F(450)], dates)
        blend = m.diagnostic(macro, panel, m.DIP, dates, lead)
        self.assertEqual(blend["sides"], [0, 0, 0])
        self.assertEqual(blend["exact_delta_pp"], {"net": "10", "max_dd": "-10"})
        panels = dict.fromkeys(b.VENUES, panel)
        report = m.campaign(macro, panels, dates)
        self.assertEqual(report["status"], "NOT_QUALIFIED")
        self.assertEqual(tuple(report["candidates"]), m.KINDS)
        for slot in report["candidates"].values():
            self.assertEqual(slot["blends"], {})
        self.assertFalse(report["candidates"][m.DIP]["concordance"]["concordant"])
        json.dumps(report, allow_nan=False)
        panel["BTC/USD"][-1].update(o="120", h="120")
        with patch.object(m.prior, "compare_lead", return_value={"below_045": True}):
            slots = m.campaign(macro, panels, dates)["candidates"]
            self.assertEqual(tuple(slots[m.DIP]["blends"]), b.VENUES)
            self.assertEqual(slots[m.PULL]["blends"], {})

    def test_loader_failure_blocks_scoring(self):
        with patch.object(m.prior, "inputs", side_effect=ValueError("pin")), \
                patch.object(m, "campaign") as score:
            with self.assertRaisesRegex(ValueError, "pin"):
                m.run()
            score.assert_not_called()
