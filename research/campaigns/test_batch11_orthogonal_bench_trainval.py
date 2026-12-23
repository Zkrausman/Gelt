from contextlib import nullcontext
from fractions import Fraction as F
import json
from pathlib import Path
from tempfile import TemporaryDirectory
import unittest
from unittest.mock import patch

from research.campaigns import batch11_orthogonal_bench_trainval as m

b = m.b


class Batch11(unittest.TestCase):
    def test_cutoff_before_payload(self):
        with TemporaryDirectory() as folder:
            root = Path(folder)
            (root / "manifest.json").touch(mode=0o600)
            good = dict(end=b.END, end_exclusive_utc="2025-09-11T00:00:00Z",
                        holdout_materialized=False, timeframe="1d", trainval={})
            for change in ({"end": b.END+b.DAY}, {"holdout_materialized": True},
                           {"end_exclusive_utc": "2026-03-20T00:00:00Z"}):
                with patch.object(b.b7, "directory", side_effect=lambda path: nullcontext(root)) as opened, \
                        patch.object(b.b8, "macro_header", return_value=good), \
                        patch.object(m, "crypto_header", side_effect=[good, good | change]), \
                        patch.object(b.b8, "macro") as macro, patch.object(b.b7, "crypto") as crypto:
                    with self.assertRaisesRegex(ValueError, "cutoff"):
                        m.inputs()
                    self.assertEqual([call.args[0].name for call in opened.call_args_list],
                                     [b.b8.MACRO, "trainval-coinbase-1d-pre20250911",
                                      "trainval-alpaca-1d-pre20250911"])
                    macro.assert_not_called()
                    crypto.assert_not_called()

    def test_permissions_and_pins(self):
        with TemporaryDirectory() as folder:
            root = Path(folder)
            m.private(root.stat(), directory=True)
            manifest = root / "manifest.json"
            manifest.write_text('{"manifest":{},"sha256":"' + m.PINS["coinbase"][0] + '"}')
            manifest.chmod(0o644)
            with self.assertRaisesRegex(ValueError, "mode"):
                m.private(manifest.lstat())
            manifest.chmod(0o600)
            m.private(manifest.lstat())
            with self.assertRaisesRegex(ValueError, "provenance"):
                m.crypto_header(root, "coinbase")
            root.chmod(0o750)
            with self.assertRaisesRegex(ValueError, "mode"):
                m.private(root.stat(), directory=True)

    def test_bad_payload_and_nonfinite(self):
        with TemporaryDirectory() as folder:
            root = Path(folder)
            pin = m.PINS["coinbase"][1]["BTC/USD"]
            (root / (pin+".json")).write_bytes(b"{}")
            with self.assertRaisesRegex(ValueError, "payload mismatch"):
                b.b7.crypto(root, {"trainval": {"BTC/USD": pin}})
            for invalid in (b"NaN", b"Infinity", b"1.2"):
                with self.assertRaises(ValueError):
                    b.b8.decode(invalid)

    def test_defensive_boundary(self):
        v = {s: [F(100)]*200 for s in b.b8.FUNDS}
        v["QQQ"][-1] = F(500)
        v["TLT"][-61] = F(50)
        v["GLD"][-121] = F(60)
        self.assertEqual(m.defensive(v, 200, 5, None, 60), "QQQ")
        v["SPY"][-1] = F(99)
        self.assertEqual(m.defensive(v, 200, 4, "QQQ", 60), "QQQ")
        self.assertEqual(m.defensive(v, 200, 5, None, 60), "TLT")
        self.assertEqual(m.defensive(v, 200, 5, None, 120), "GLD")
        v["GLD"][-1] = F(60)
        self.assertIsNone(m.defensive(v, 200, 5, "QQQ", 120))

    def test_ema_and_hysteresis(self):
        x = m.indicators([F(100)]*49+[F(200)], m.CRYPTO[0])
        self.assertEqual(x[:-1], [0]*50)
        self.assertEqual(x[-1], (1+F(2, 21))/(1+F(2, 51)))
        self.assertIsNone(m.trend({"a": F(21, 20)}, None, True))
        self.assertEqual(m.trend({"a": F(19, 20), "b": 2}, "a", True), "a")
        self.assertIsNone(m.trend({"a": F(94, 100), "b": 2}, "a", True))
        self.assertEqual(m.trend({"b": 2, "a": 2}, None, True), "a")

    def test_variance_gate(self):
        scores = m.indicators([F(100)]*40+[F(101), F(200)], m.CRYPTO[1])
        self.assertEqual(scores[-3:], [0, F(101, 100), 0])
        self.assertIsNone(m.trend({"a": 1}, "a", False))

    def test_net_trip_breakers_and_dust(self):
        dates = b.DATES[:4]
        panel = {"a": [dict(o=o) for o in ("1", "100", "50", "50")]}
        def run():
            return m.replay(panel, dates, dict(zip(dates, range(4))),
                            lambda i, held: "a" if i else None, True, 2)
        row, marks, held = run()
        self.assertEqual(held, [None, "a", "a", None])
        ratio = F(995, 2006)
        self.assertEqual(marks[-1], 50+450*ratio)
        self.assertEqual(F(row["mean_bps"]), (ratio-1)*10000)
        self.assertFalse(row["expectancy_ok"])
        self.assertEqual((row["sides"], row["trips"], row["dust"]), (2, 1, 0))
        self.assertEqual(row["hard"]["count"], 1)
        self.assertEqual(row["peak"]["count"], 1)
        panel["a"][-1]["o"] = "1"
        with self.assertRaisesRegex(ValueError, "invalid exit"):
            run()

    def test_correlation(self):
        x = list(map(F, [500, 450, 500, 450]))
        y = list(map(F, [500, 500, 450, 500]))
        self.assertTrue(m.compare_lead(x, y)["below_045"])
        self.assertFalse(m.compare_lead(x, x)["below_045"])
        self.assertIsNone(m.compare_lead(x, [F(500)]*4)["below_045"])
        self.assertEqual(m.compare_lead(x, x)["daily"], "1.000000")

    def test_lossless_pearson(self):
        x = list(map(F, [0, 1, 2]))
        y = list(map(F, [1, 0, 0]))
        display, exact, below = m.pearson(x, y)
        self.assertEqual(display, "-0.866025")
        self.assertTrue(below)
        num = int(exact["numerator_hex"], 16)
        self.assertLess(num, 0)
        self.assertEqual(F(num*num, int(exact["radicand_hex"], 16)), F(3, 4))
        with patch.object(b, "moments", return_value=(1, 1, 0, 0, 20, 20, 9)):
            self.assertFalse(m.pearson(x, y)[2])

    def test_synthetic_full_matrix(self):
        dates = b.DATES[:80]
        macro = {s: [dict(ts=t, o="100", c="100") for t in (1609718400, *dates)]
                 for s in b.b8.FUNDS}
        panel = {s: [dict(ts=t, o=str(100+i), c=str(100+i)) for i, t in enumerate(dates)]
                 for s in b.b7.PAIR}
        result = m.campaign(macro, dict.fromkeys(b.VENUES, panel), dates)
        json.dumps(result, allow_nan=False)
        self.assertEqual(result["status"], "NOT_QUALIFIED")
        self.assertEqual(tuple(result["candidates"]), m.ETF+m.CRYPTO)
        for kind, item in result["candidates"].items():
            for name, rows in item["books"].items():
                self.assertEqual([r["stress"] for r in rows], [1, 2, 3])
                for row in rows:
                    if kind in m.ETF:
                        self.assertEqual(tuple(row["vs_lead"]), b.VENUES)
                    else:
                        self.assertEqual(tuple(row["vs_lead"]), (name,))
                        self.assertEqual(row["sides"], 2)
                        self.assertFalse(item["concordance"]["concordant"])
        panel[b.b7.PAIR[0]].pop()
        with self.assertRaisesRegex(ValueError, "panel mismatch"):
            m.prepare(panel, m.CRYPTO[0], dates)
