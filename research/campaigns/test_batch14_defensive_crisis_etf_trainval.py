from contextlib import nullcontext
from fractions import Fraction as F
import json
from pathlib import Path
from tempfile import TemporaryDirectory
import unittest
from unittest.mock import patch

from research.campaigns import batch14_defensive_crisis_etf_trainval as m

b = m.b


def fixture():
    sessions = [1609718400+i*b.DAY for i in range(206)]
    sessions[201:] = [t+2*b.DAY for t in sessions[201:]]
    panel = {s: [dict(ts=t, c="100", o="100") for t in sessions] for s in b.b8.FUNDS}
    panel["SPY"][199]["c"] = "90"
    panel["GLD"][199]["c"] = "110"
    panel["GLD"][201]["o"] = "120"
    panel["GLD"][202]["o"] = "90"
    dates = tuple(range(sessions[0], sessions[-1]+b.DAY, b.DAY))
    return panel, dates, sessions


class Batch14(unittest.TestCase):
    def test_strict_gate_and_positive_only(self):
        c = {s: [F(100)]*200 for s in b.b8.FUNDS}
        c["QQQ"][-1] = F(200)
        c["TLT"][-1] = c["GLD"][-1] = F(101)
        self.assertIsNone(m.target(c, 200, m.REGIME))
        c["SPY"][-1] = F(99)
        self.assertEqual(m.target(c, 200, m.REGIME), "GLD")
        c["TLT"][-1] = c["GLD"][-1] = F(100)
        self.assertIsNone(m.target(c, 200, m.REGIME))

    def test_dual_and_squared_volatility(self):
        c = {s: [F(100)]*121 for s in b.b8.FUNDS}
        c["SPY"][-1] = F(300)
        c["XLE"][-1] = c["XLE"][-61] = F(150)
        c["SMH"][-1] = F(110)
        self.assertIsNone(m.target(c, 120, m.DUAL))
        self.assertEqual(m.target(c, 121, m.DUAL), "SMH")
        self.assertEqual(m.score(c["SMH"], 121, m.VOL), F(400, 19))
        c["XLE"][-2] = F(50)
        self.assertEqual(m.target(c, 121, m.VOL), "SMH")
        c["SMH"][-21:] = [F(110)]*21
        self.assertIsNone(m.score(c["SMH"], 121, m.VOL))
        self.assertEqual(m.target(c, 121, m.VOL), "XLE")

    def test_causal_lag_across_closures(self):
        panel, dates, sessions = fixture()
        schedule = m.plan(panel, m.REGIME)
        size = F(450*2000, 2001)
        for lag in (0, 1):
            marks, events, info = m.replay(panel, schedule, m.REGIME, dates, 450, 1, lag)
            entry, exit_ts = sessions[200+lag:202+lag]
            self.assertEqual(events, [entry, exit_ts])
            self.assertEqual(info["sides"], 2)
            self.assertEqual(marks[dates.index(entry)], size)
            ratio = F(90, 120) if lag else F(120, 100)
            self.assertEqual(marks[-1], size*ratio*F(1999, 2000))
        panel["GLD"][200]["c"] = "500"
        panel["SPY"][200]["c"] = "80"
        updated = m.plan(panel, m.REGIME)
        self.assertEqual(updated[1][:201], schedule[1][:201])
        changed = m.replay(panel, updated, m.REGIME, dates, 450, 1, 1)[0]
        cut = dates.index(sessions[202])
        self.assertEqual(changed[:cut], marks[:cut])
        self.assertNotEqual(changed[cut], marks[cut])
        start = dates.index(sessions[201])
        self.assertEqual(m.replay(panel, schedule, m.REGIME, dates[start:], 225, 1, 1)[1], [])

    def test_replacement_and_terminal(self):
        panel, dates, sessions = fixture()
        actions = [None]*200 + ["GLD", "TLT", "TLT", "TLT", "TLT", "TLT"]
        path, events, info = m.replay(panel, (sessions, actions), m.REGIME, dates, 225, 3, 0)
        self.assertEqual(events, [sessions[200], sessions[201], sessions[-1]])
        self.assertEqual(info["sides"], 4)
        self.assertFalse(info["turnover_ok"])
        self.assertEqual(path[-1]+F(info["fees_usd"]), 225+F(225*2000, 2003)/5)
        panel["GLD"][201]["o"] = "1"
        with self.assertRaisesRegex(ValueError, "invalid exit"):
            m.replay(panel, (sessions, actions), m.REGIME, dates, 225, 3, 0)

    def test_year_boundary_and_exact_delta(self):
        dates = tuple(1640908800+i*b.DAY for i in range(366))
        marks = [F(500), F(400)]+[F(550)]*364
        year = m.bear(marks, dates, dates[:2])
        self.assertEqual((year["pnl_usd"], year["max_dd"], year["switches"]), ("50", "1/5", 1))
        base = b.audit([F(500)]*366, dates)
        self.assertEqual(m.delta(base, b.audit(marks, dates))["exact_pp"],
                         {"net": "10", "max_dd": "20"})

    def test_real_loader_rejects_bad_pins_before_scoring(self):
        with TemporaryDirectory() as folder:
            root = Path(folder)
            manifest = root / "manifest.json"
            manifest.touch(mode=0o600)
            for name, pin in [("macro", b.b8.PIN)]+[(v, m.prior.PINS[v][0]) for v in b.VENUES]:
                manifest.write_text(json.dumps({"manifest": {}, "sha256": pin}))
                with patch.object(b.b7, "directory", return_value=nullcontext(root)), \
                        patch.object(m, "benchmarks") as score:
                    with self.assertRaisesRegex(ValueError, "pin mismatch|provenance"):
                        if name == "macro":
                            m.run()
                        else:
                            m.prior.crypto_header(root, name)
                    score.assert_not_called()

    def test_socket_guard(self):
        with self.assertRaises(PermissionError):
            b.offline("socket.connect", ())
