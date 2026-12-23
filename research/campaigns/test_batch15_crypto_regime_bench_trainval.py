from contextlib import nullcontext
from fractions import Fraction as F
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory
import unittest
from unittest.mock import patch

from research.campaigns import batch15_crypto_regime_bench_trainval as m

b = m.b


def fixture(n):
    dates = b.DATES[:n]
    return dates, {s: [dict(ts=t, o="100", c="100") for t in dates] for s in b.b7.PAIR}


class Batch15(unittest.TestCase):
    def test_exact_trips_lag_terminal_and_dust(self):
        dates, panel = fixture(87)
        rows = panel["BTC/USD"]
        rows[80]["c"] = "110"
        rows[82]["o"] = "105"
        rows[-1].update(o="120", c="999")
        for cap in (225, 450):
            for k in (1, 2, 3):
                for lag in (0, 1):
                    marks, held, r = m.replay(panel, dates, m.SLOW, cap, k, lag)
                    size = F(cap*10000, 10000+15*k)
                    gross = size*120/(105 if lag else 100)
                    fee = gross*25*k/10000
                    self.assertEqual(held.index("BTC/USD"), 81+lag)
                    self.assertIsNone(held[-1])
                    self.assertEqual(marks[-1], gross-fee)
                    self.assertEqual(F(r["fees_usd"]), cap-size+fee)
                    self.assertEqual(F(r["mean_net_bps"]), 10000*((gross-fee)/cap-1))
                    self.assertEqual((r["sides"], r["trips"], r["dust"]), (2, 1, 0))
        rows[-1]["o"] = "1"
        with self.assertRaisesRegex(ValueError, "dust"):
            m.replay(panel, dates, m.SLOW, 225, 2, 0)

    def test_vol_gate_is_strict_and_entry_only(self):
        v = [F(100)]
        for i in range(20):
            v.append(v[-1]*(F(26, 25) if i % 2 else F(24, 25)))
        self.assertFalse(m.quiet(v, 21))
        panel = {"BTC/USD": [F(100)]*55+[F(101)]}
        self.assertEqual(m.target(m.CAP, panel, 56, None), "BTC/USD")
        panel["BTC/USD"][-1] = F(150)
        self.assertIsNone(m.target(m.CAP, panel, 56, None))
        self.assertEqual(m.target(m.CAP, panel, 56, "BTC/USD"), "BTC/USD")
        panel["BTC/USD"].append(F(99))
        self.assertIsNone(m.target(m.CAP, panel, 57, "BTC/USD"))

    def test_dual_cadence_and_no_future_close(self):
        c = {s: [F(100)]*106 for s in b.b7.PAIR}
        c["BTC/USD"][90] = F(110)
        c["ETH/USD"][90] = F(120)
        c["ETH/USD"][60] = F(121)
        self.assertIsNone(m.target(m.DUAL, c, 90, None))
        self.assertEqual(m.target(m.DUAL, c, 91, None), "BTC/USD")
        c["ETH/USD"][91] = F(1000)
        self.assertEqual(m.target(m.DUAL, c, 104, "BTC/USD"), "BTC/USD")
        self.assertIsNone(m.target(m.DUAL, c, 105, "BTC/USD"))

    def test_concordance_both_venues_and_turnover(self):
        dates, panel = fixture(260)
        for n, i in enumerate(range(80, 240, 16)):
            rows = panel["BTC/USD"]
            rows[i]["c"] = str(110+n)
            rows[i+1]["c"] = str(90-n)  # strict new 30-day low
            rows[i+2]["o"] = "120"
        panels = dict.fromkeys(b.VENUES, panel)
        row = m.scenario(panels, dates, m.SLOW, 450, 0, {})
        self.assertTrue(row["descriptive_screens_met"])
        self.assertEqual(row["concordance"]["agreement"], "1")
        self.assertEqual(row["books"]["coinbase"][1]["trips"], 10)
        panels["alpaca"] = fixture(260)[1]
        row = m.scenario(panels, dates, m.SLOW, 450, 0, {})
        self.assertFalse(row["concordance"]["concordant"])
        self.assertFalse(row["books"]["alpaca"][1]["expectancy_ok"])
        self.assertFalse(row["descriptive_screens_met"])
        with self.assertRaisesRegex(ValueError, "both venues"):
            m.campaign({}, {"coinbase": panel}, dates)

    def test_failed_pin_stops_before_payload_or_campaign(self):
        with TemporaryDirectory() as folder:
            root = Path(folder)
            path = root/"manifest.json"
            path.write_text('{"manifest":{},"sha256":"wrong"}')
            path.chmod(0o600)
            with patch.object(b.b7, "directory", return_value=nullcontext(root)), \
                    patch.object(b.b8, "macro") as macro, patch.object(m, "campaign") as score:
                with self.assertRaisesRegex(ValueError, "pin"):
                    m.run()
                macro.assert_not_called()
                score.assert_not_called()
            for venue in b.VENUES:
                with self.assertRaisesRegex(ValueError, "provenance"):
                    m.prior.crypto_header(root, venue)
                pin = m.prior.PINS[venue][1]["BTC/USD"]
                (root/(pin+".json")).write_bytes(b"tampered")
                with self.assertRaisesRegex(ValueError, "payload mismatch"):
                    b.b7.crypto(root, {"trainval": {"BTC/USD": pin}})

    def test_cli_blocks_sockets_and_overrides(self):
        r = subprocess.run([sys.executable, "-m", m.__name__, "--override"],
                           capture_output=True, check=False)
        self.assertNotEqual(r.returncode, 0)
        self.assertEqual(r.stdout, b"")
        self.assertIn(b"no overrides", r.stderr)
        code = ("import runpy,sys,socket; "
                f"import {m.prior.__name__} as prior; prior.inputs=socket.socket; "
                f"runpy.run_module('{m.__name__}',run_name='__main__')")
        r = subprocess.run([sys.executable, "-c", code], capture_output=True, check=False)
        self.assertIn(b"network disabled", r.stderr)
