"""Offline invented fixtures for the frozen Batch 8 rules."""
from fractions import Fraction as F
from pathlib import Path
import socket
import tempfile
import unittest
from unittest.mock import patch

from research.campaigns import batch8_multiregime_trainval as b


def panel(symbols, n):
    return {s: [dict(ts=1609459200+i*b.p.DAY, o="100", c="100") for i in range(n)]
            for s in symbols}


class Batch8(unittest.TestCase):
    def setUp(self):
        self.enterContext(patch.object(socket, "socket", side_effect=AssertionError("offline")))

    def test_entire_inventory_before_decode(self):
        base = Path(self.enterContext(tempfile.TemporaryDirectory()))
        manifests = []
        for i, name in enumerate((b.MACRO, "trainval-coinbase-1d", "trainval-alpaca-1d")):
            root = base / name
            root.mkdir()
            raw = bytes([i])
            pin = b.digest(raw)
            (root / (pin+".json")).write_bytes(raw if i < 2 else b"bad")
            manifests.append(dict(trainval={"fixture": pin}))
        with patch.object(b.prior, "BASE", base), patch.object(b, "macro_header", return_value=manifests[0]), \
                patch.object(b.prior, "header", side_effect=manifests[1:]), patch.object(b, "macro") as load:
            with self.assertRaisesRegex(ValueError, "payload"):
                b.campaign()
            load.assert_not_called()

    def test_macro_pin_and_link(self):
        root = Path(self.enterContext(tempfile.TemporaryDirectory()))
        (root/"manifest.json").write_text('{"manifest": {}, "sha256": "wrong"}')
        with self.assertRaises(ValueError):
            b.macro_header(root)
        (root/"alias").symlink_to(root)
        with self.assertRaises(OSError), b.prior.directory(root/"alias"):
            self.fail("link followed")

    def test_gate_uses_prior_200_only(self):
        c = {s: [F(100)]*201 for s in b.FUNDS}
        c["GLD"][198:200] = [F(105), F(110)]
        c["SPY"][200] = F(500)
        for n in (20, 60, 120):
            self.assertIsNone(b.choose(c, 199, 0, None, n, 0, True))
            self.assertIsNone(b.choose(c, 200, 0, None, n, 0, True))
            self.assertEqual(b.choose(c, 200, 0, None, n, 0, False), "GLD")
        c["SPY"][199] = F(101)
        self.assertEqual(b.choose(c, 200, 0, None, 20, 0, True), "GLD")
        self.assertEqual(b.choose(c, 200, 4, "SMH", 20, 0, False), "SMH")

    def test_year_carry_and_costs(self):
        data = panel(b.FUNDS, 368)
        for row in data["SPY"][365:]:
            row["o"] = "110"
        report = b.simulate(data, 225, 1, 0)[0]
        a, z = report["years"].values()
        self.assertEqual((a["switches"], z["switches"], a["trips"], z["trips"]), (1, 1, 0, 1))
        self.assertIsNone(a["mean_bps"])
        self.assertAlmostEqual((1+a["net_pct"]/100)*(1+z["net_pct"]/100), 1.1*9995/10005)
        self.assertAlmostEqual(report["overall"]["fee_pct"], 100*2.1*5/10005)

    def test_breakout_families_and_exit(self):
        for n, m in b.BREAKOUTS:
            data = panel(b.prior.PAIR, 240)
            data["BTC/USD"][n]["c"] = "101"
            data["BTC/USD"][n+1]["c"] = "99"
            data["ETH/USD"][n+1]["c"] = "102"
            for cap in (225, 450):
                r, dates, signals, daily = b.simulate(data, cap, 2, n, m)
                self.assertEqual(signals[:2], [("BTC/USD",), (None,)])
                self.assertEqual(len(dates), 240-n-2)
                self.assertAlmostEqual(daily[0], -80/10030)
                self.assertIn("expectancy", r["failed"])
                self.assertEqual(r["overall"]["trips"], 1)
                self.assertAlmostEqual(r["annualized"], 365/len(dates))
                out = b.screen(data, data, cap, n, m)
                self.assertEqual(out["comparison"]["overlap_sides"], 2)
                self.assertFalse(out["trainval_only_pass"])

    def test_gap_rejected(self):
        data = panel(b.prior.PAIR, 200)
        for rows in data.values():
            del rows[50]
        with self.assertRaisesRegex(ValueError, "gap"):
            b.simulate(data, 225, 1, 20, 10)

    def test_repin_does_not_replace_calendar(self):
        from research.factory.ledger import encode
        root = Path(self.enterContext(tempfile.TemporaryDirectory()))
        dates = [i*b.p.DAY for i in range(1288)]
        expected = b.identity(dates)
        pins = {s: b.digest(s.encode()) for s in b.FUNDS}
        for pin in pins.values():
            (root/(pin+".json")).touch()
        dates[500] += b.p.DAY
        del dates[501]
        dates.append(1288*b.p.DAY)
        m = dict(sessions=dates, calendar_sha256=b.CALENDAR, start=0, end=1290*b.p.DAY,
                 holdout_materialized=False, schema="gelt.macro-etf-train-val.v1",
                 provenance=b.etf.provenance(False), trainval=pins)
        pin = b.identity(m)
        (root/"manifest.json").write_bytes(encode(dict(manifest=m, sha256=pin)))
        with patch.object(b, "PIN", pin), patch.object(b, "SESSION_PIN", expected):
            with self.assertRaisesRegex(ValueError, "session digest"):
                b.macro_header(root)
