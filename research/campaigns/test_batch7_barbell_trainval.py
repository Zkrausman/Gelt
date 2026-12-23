"""Invented fixtures only."""
from fractions import Fraction as F
from pathlib import Path
import socket
import tempfile
import unittest
from unittest.mock import patch

from research.campaigns import batch7_barbell_trainval as b
from research.factory.ledger import encode


def rows(n):
    return [dict(ts=i*b.p.DAY, o="100", h="110", l="90", c=str(100+i%4)) for i in range(n)]


class Batch7(unittest.TestCase):
    def setUp(self):
        self.enterContext(patch.object(socket, "socket", side_effect=AssertionError("offline")))
        self.root = Path(self.enterContext(tempfile.TemporaryDirectory()))

    def test_prefix(self):
        pins = {s: b.digest(s.encode()) for s in b.PANEL}
        m = dict(venue="alpaca", timeframe="1d", start=1677974400, end=1773964800,
                 validation=1749945600, schema="gelt.train-val-airlocked.v1", trainval=pins,
                 counts={s: 693 if s == "SOL/USD" else 1111 for s in pins}, source_sha256="source")
        pin = b.identity(m)
        (self.root / "manifest.json").write_bytes(encode(dict(manifest=m, sha256=pin)))
        for v in pins.values():
            (self.root / (v+".json")).touch()
        for args in [("wrong", "source"), (pin, "wrong")]:
            with self.assertRaises(ValueError):
                b.header(self.root, "alpaca", *args)
        self.assertEqual(b.header(self.root, "alpaca", pin, "source"), m)
        with self.assertRaisesRegex(ValueError, "payload"):
            b.crypto(self.root, m)
        extra = self.root / "extra"
        extra.touch()
        with self.assertRaises(ValueError):
            b.header(self.root, "alpaca", pin, "source")
        extra.unlink()
        extra.symlink_to(self.root)
        with self.assertRaises(OSError), b.directory(extra):
            self.fail("link accepted")

    def test_bad_bar(self):
        for ts in [0, 2*b.p.DAY]:
            data = rows(2)
            data[-1]["ts"] = ts
            raw = encode(dict(symbol="BTC/USD", bars=data))
            pin = b.digest(raw)
            (self.root / (pin+".json")).write_bytes(raw)
            with self.assertRaises(ValueError):
                b.crypto(self.root, dict(start=0, end=2*b.p.DAY, counts={"BTC/USD": 2},
                                         trainval={"BTC/USD": pin}))

    def test_adjacent(self):
        a = dict.fromkeys(b.PAIR, rows(163))
        other = dict(a)
        other[b.PAIR[0]] = rows(163)
        del other[b.PAIR[0]][12]
        self.assertEqual(b.overlap(a, other, 0)[b.PAIR[0]]["days"], 160)
        self.assertNotIn(13*b.p.DAY, b.adjacent(other[b.PAIR[0]], 0))
        other[b.PAIR[0]].pop()
        with self.assertRaises(ValueError):
            b.overlap(a, other, 0)

    def test_rotation(self):
        c = {"SPY": [1]*20+[100], "GLD": [1]*20+[2], "XLE": [1]*20+[2]}
        self.assertEqual(b.target("A", c, 21, 0, None), "GLD")
        self.assertEqual(b.target("A", c, 21, 1, "XLE"), "XLE")
        self.assertIsNone(b.target("A", {"GLD": [1]*21}, 21, 0, "GLD"))

    def test_costs_and_warmup(self):
        data = {s: rows(59) for s in b.PAIR}
        data["BTC/USD"][55]["c"] = "110"
        data["BTC/USD"][56]["c"] = "90"
        for cap in (225, 450):
            for k in (1, 2, 3):
                stats, dd, daily, signals = b.simulate(data, 56*b.p.DAY, "B", cap, k)
                self.assertEqual(signals, [("BTC/USD",), (None,)])
                loss = F(40*k, 10000+15*k)
                self.assertEqual(max(dd.values()), loss)
                self.assertEqual(stats["fee_pct"], float(100*loss))
                self.assertEqual(daily, [-float(loss), 0])
                self.assertIn("turnover", stats["failed"])
                if k == 2:
                    self.assertIn("expectancy_2x", stats["failed"])
        data["BTC/USD"][55]["c"] = "100"
        self.assertEqual(b.simulate(data, 56*b.p.DAY, "B", 225, 1)[0]["trips"], 0)

    def test_sizing(self):
        for floor, band in [(100, 25), (150, 50)]:
            rate = F(15, 10000)
            self.assertEqual(b.buy(floor, 225, rate, floor, band), 0)
            self.assertEqual(b.buy(500, 225, rate, floor, band)*(1+rate), 225)
            self.assertEqual(b.buy(band, 225, F(0), 0, band), 0)

    def test_terminal_and_thin_concordance(self):
        data = {s: rows(220) for s in b.PAIR}
        data["BTC/USD"][55]["c"] = "110"
        data["BTC/USD"][-1]["o"] = "110"
        stats, dd, path = b.sleeve(data, 56*b.p.DAY, "B", 225)
        self.assertEqual(stats[0]["trips"], 1)
        self.assertEqual(path["sides"], 2)
        self.assertEqual(len(dd), 164)
        self.assertGreater(stats[0]["net_pct"], 0)
        self.assertFalse(b.concordance(path, path)["concordant"])
        data["BTC/USD"][-1]["c"] = "90"
        self.assertEqual(b.sleeve(data, 56*b.p.DAY, "B", 225), (stats, dd, path))

    def test_last_bad_digest_blocks_every_decoder(self):
        with patch.object(b, "BASE", self.root), patch.object(b, "header") as header, \
                patch.object(b.p, "load", return_value={}) as load, \
                patch.object(b, "crypto", return_value={}) as crypto:
            manifests = []
            for index, name in enumerate(b.PINS):
                root = self.root / name
                root.mkdir()
                payload = encode(dict(invented=index))
                pin = b.digest(payload)
                (root / (pin+".json")).write_bytes(payload if index < 2 else b"wrong")
                manifests.append(dict(trainval={"fixture": pin}, validation=0))
            header.side_effect = manifests
            with self.assertRaisesRegex(ValueError, "payload"):
                b.inputs()
            load.assert_not_called()
            crypto.assert_not_called()
