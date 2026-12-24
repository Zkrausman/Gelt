"""Synthetic OHLC checks plus reconciliation of published, aggregate results."""
from fractions import Fraction as F
from itertools import product
import json
from pathlib import Path
import unittest
from unittest.mock import patch

from research.campaigns import batch22_chandelier_hysteresis_trainval as trial

b = trial.b
REPORTS = Path(__file__).resolve().parents[2]/"docs/research"


def panel(dates, symbols, default=100):
    return {s: [dict(ts=t, o=str(default), h=str(default+1), l=str(default-1), c=str(default))
                for t in dates] for s in symbols}


class Signals(unittest.TestCase):
    def test_true_range_gaps_and_exact_threshold(self):
        rows = [dict(h="102", l="98", c="100"), dict(h="109", l="106", c="108"),
                dict(h="102", l="98", c="100"), dict(h="104", l="97", c="100")]
        self.assertEqual(trial.true_ranges(rows), [None, 9, 10, 7])
        ranges = [None]+[F(2)]*20+[F(500)]
        self.assertTrue(trial.stopped(F(106), F(100), ranges, 21, F(3)))
        self.assertFalse(trial.stopped(F(106), F(100)+F(1, 10**16), ranges, 21, F(3)))
        self.assertFalse(trial.stopped(F(106), F(100), ranges, 22, F(3)))
        with self.assertRaises(ValueError):
            trial.stopped(F(106), F(100), ranges, 20, F(3))

    def test_close_causality_and_actual_entry_anchor(self):
        dates = b.DATES[:66]
        p = panel(dates, b.b7.PAIR)
        coin = "BTC/USD"
        for i, close in ((55, 101), (56, 112), (57, 101), (58, 101), (59, 89), (60, 89)):
            p[coin][i].update(c=str(close), h=str(max(101, close)), l=str(min(99, close)))
        now, delayed = (trial.chandelier(p, dates, F(3), lag) for lag in (0, 1))
        self.assertEqual(now[55:59], [None, coin, coin, None])
        # The 112 close occurred before the delayed entry. Its high may
        # affect ATR, but using 112 as a held high would cause an early sale.
        self.assertEqual(delayed[56:62], [None, coin, coin, coin, coin, None])
        p[coin][56].update(c="77", l="77")
        self.assertEqual(trial.chandelier(p, dates, F(3), 0)[:57], now[:57])
        p[coin][55].update(c="140", h="140")
        self.assertIsNone(trial.chandelier(p, dates, F(3), 0)[56])

    def test_margin_is_on_unsquared_score(self):
        for margin in trial.MARGINS:
            limit = (1+F(margin, 10000))**2
            regular = {"XLE": F(1), "QQQ": limit}
            self.assertEqual(trial.choose((regular, {}), "XLE", margin, False), "XLE")
            regular["QQQ"] += F(1, 10**18)
            self.assertEqual(trial.choose((regular, {}), "XLE", margin, False), "QQQ")
        equal = {"SMH": F(1), "QQQ": F(1)}
        self.assertEqual(trial.choose((equal, {}), "SMH", None, False), "QQQ")
        self.assertEqual(trial.choose((equal, {}), "SMH", 500, False), "SMH")
        self.assertEqual(trial.choose((equal, {}), "XLE", 500, False), "QQQ")

    def test_defensive_pool_only_when_no_risk_is_eligible(self):
        scores = ({"TLT": F(3)}, {"GLD": F(4)})
        self.assertEqual(trial.choose(scores, "TLT", 500, False), "TLT")
        self.assertEqual(trial.choose(scores, "TLT", 500, True), "GLD")
        scores[0]["QQQ"] = F(1)
        self.assertEqual(trial.choose(scores, None, 500, True), "TLT")
        self.assertIsNone(trial.choose(({"TLT": F(1)}, {}), "TLT", 500, True))
        dates = b.DATES[:124]
        p = panel(dates, b.b8.FUNDS)
        p["GLD"][60]["c"] = "99"
        p["TLT"][60]["c"] = "101"
        p["QQQ"][121]["c"] = "101"
        reg, defensive = trial.fund_scores(p, dates)[121]
        self.assertEqual(reg, {})
        self.assertEqual(defensive, {"GLD": F(1, 99)**2})
        self.assertIn("QQQ", trial.fund_scores(p, dates)[122][0])

    def test_lag_uses_predecision_holding_and_traded_sessions(self):
        dates = b.DATES[:8]
        sessions = (dates[1], dates[2], dates[5], dates[6], dates[7])
        p = panel(sessions, ("QQQ", "XLE"))
        scores = [({"XLE": F(1)}, {})]+[({"QQQ": F(104, 100)**2, "XLE": F(1)}, {})]*4
        path, events = trial.replay(p, sessions, scores, dates, 1, 1, (500, False))
        self.assertEqual(path[:2], [225, 225])
        self.assertEqual(path[2], path[4])
        self.assertEqual(events[0][:3], (dates[2], None, "XLE"))
        self.assertEqual(events[1][:3], (dates[5], "XLE", "QQQ"))
        self.assertEqual(path[-1]+sum(x[3] for x in events), 225)
        self.assertTrue(all(type(x) is F for x in path))

    def test_exact_taker_conservation_and_turnover(self):
        dates = b.DATES[:5]
        coin = "BTC/USD"
        p = panel(dates, [coin])
        for stress in (1, 2, 3):
            path, events = trial.replay(p, dates, [None, coin, coin, None, None], dates, stress, 0)
            self.assertEqual(path[1], 225/(1+F(25*stress, 10000)))
            self.assertEqual(path[-1]+sum(x[3] for x in events), 225)
            audit = trial.turnover(events, dates[0], dates[-1], True)
            self.assertEqual((audit["count"], audit["rolling365"]), (1, 1))
            self.assertEqual(F(audit["annualized"]), F(365, 4))
            self.assertFalse(audit["within_limit"])
        self.assertEqual(trial.turnover(events, dates[0], dates[-1], False)["count"], 2)

    def test_window_aggregate_equals_direct_slice(self):
        bounds = list(trial.prior.windows(b.DATES))
        self.assertEqual(len(bounds), 737)
        path = [F(500)+F((i*173) % 431-210, 2) for i in range(len(b.DATES))]
        for (i, j), row in zip(bounds, trial.slices(path, bounds), strict=True):
            net, dd, hard, peak = trial.prior.stats(path[i:j+1])
            self.assertEqual(row, (net, dd, bool(hard), bool(peak)))
        tied = trial.rolling([F(500)]*len(path), bounds)
        self.assertEqual((tied["net_window"], tied["dd_window"], tied["breached"]), (0, 0, 0))
        self.assertEqual(list(trial.slices([F(500), F(425)], [(0, 1)])),
                         [(F(-3, 20), F(3, 20), True, True)])

    def test_cutoff_rejected_before_scoring_or_input_override(self):
        sessions = b.DATES[-3:]
        macro = panel(sessions, b.b8.FUNDS)
        panels = {v: panel(b.DATES, b.b7.PAIR) for v in b.VENUES}
        with patch.object(b.b8, "SESSION_PIN", b.identity(list(sessions))):
            self.assertEqual(trial.prior.aligned(macro, panels), sessions)
            for rows in (macro["SPY"], macro["GLD"], panels["coinbase"]["BTC/USD"],
                         panels["alpaca"]["ETH/USD"]):
                rows[-1]["ts"] = b.END
                with self.assertRaisesRegex(ValueError, "cutoff or alignment"):
                    trial.campaign(macro, panels)
                rows[-1]["ts"] = sessions[-1]
        with patch.object(trial.sys, "argv", ["batch22", "--input"]), \
                patch.object(trial.sys, "addaudithook") as audit, \
                patch.object(trial.crypto.prior, "inputs") as inputs:
            with self.assertRaisesRegex(SystemExit, "no overrides"):
                trial.main()
            inputs.assert_not_called()
            audit.assert_called_once_with(b.offline)
        with self.assertRaises(PermissionError):
            b.offline("socket.connect", ())


class Report(unittest.TestCase):
    def test_frozen_grid_and_published_controls(self):
        d = json.loads((REPORTS/"batch22-chandelier-hysteresis.json").read_text())
        control = json.loads((REPORTS/"batch20-spyscale-barbell-plateau.json").read_text())
        bear = json.loads((REPORTS/"batch18-volcap-lowvol-plateau.json").read_text())
        self.assertEqual((d["status"], d["tier3_locked"], d["route"], d["holdout_accessed"]),
                         ("NOT_QUALIFIED", True, "ROUTE_SHADOW_ONLY", False))
        self.assertEqual((d["end_exclusive"], d["days"], len(d["windows"])), ("2025-09-11", 921, 737))
        self.assertEqual(d["k"], [None, "12/5", "27/10", "3", "33/10", "18/5"])
        self.assertEqual(d["funds"], [[None, False]]+[
            [margin, flag] for margin, flag in product((400, 450, 500, 550, 600), (False, True))])
        self.assertEqual(d["grid_indices"], [[i, j] for i, j in product(range(6), range(11))])
        key = lambda c: (c["venue"], c["stress"], c["lag"])
        expected = {key(c): c["books"]["unscaled"] for c in control["cases"]}
        self.assertCountEqual(map(key, d["cases"]), product(b.VENUES, (1, 2, 3), (0, 1)))
        for case in d["cases"]:
            self.assertEqual((len(case["grid"]), len(case["spot"]), len(case["funds"])), (66, 6, 11))
            ref = expected[key(case)]
            self.assertEqual(case["grid"][0]["metrics"], ref["metrics"])
            for name, column in (("net", 0), ("dd", 1)):
                worst = ref["rolling"]["worst_"+name]
                row = case["grid"][0]["rolling"]
                self.assertEqual(d["windows"][row[name+"_window"]], [worst["start"], worst["end"]])
                self.assertEqual(row["worst_"+name+"_pct"], worst["metrics"][column])
        self.assertCountEqual([(x["fund"], x["stress"], x["lag"]) for x in d["bear_2022"]],
                              product(range(11), (1, 2, 3), (0, 1)))
        original = {(r["stress"], r["lag"]): r["account"] for r in bear["bear_2022"] if r["cap"] == 225}
        for row in d["bear_2022"]:
            if row["fund"] == 0:
                self.assertEqual(row["metrics"], original[row["stress"], row["lag"]])

    def test_all_neighbor_ids_and_renderer(self):
        d = json.loads((REPORTS/"batch22-chandelier-hysteresis.json").read_text())
        self.assertEqual(trial.markdown(d), (REPORTS/"batch22-chandelier-hysteresis.md").read_text())
        for flag, name in enumerate(("off", "on")):
            neighbors = {n for n, (i, j) in enumerate(d["grid_indices"]) if i and j
                         and d["funds"][j][1] == bool(flag) and (i, j) != (3, 5+flag)}
            self.assertEqual(len(neighbors), 24)
            common = neighbors.copy()
            for case in d["cases"]:
                passed = {n for n in neighbors if F(case["grid"][n]["metrics"][1]) < 15
                          and not any(case["grid"][n]["metrics"][2:])}
                common &= passed
                self.assertEqual(case["stability"][name]["count"], len(passed))
                for row in case["grid"]:
                    for key in ("net_window", "dd_window"):
                        self.assertIn(row["rolling"][key], range(737))
            self.assertEqual(d["joint"][name], dict(count=len(common), fraction=str(F(len(common), 24))))
