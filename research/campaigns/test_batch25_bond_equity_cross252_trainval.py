"""Invented prices and aggregate receipts only. No private cache is needed."""
from contextlib import nullcontext
from datetime import date
from fractions import Fraction as F
import json
from pathlib import Path
from tempfile import TemporaryDirectory
import unittest
from unittest.mock import patch

from research.campaigns import batch25_bond_equity_cross252_trainval as trial

b = trial.b
CROSS, OWN, LOW = trial.CROSS, trial.OWN, trial.LOW
REPORT = Path(__file__).resolve().parents[2]/"docs/research/batch25-bond-equity-cross252.json"


def day(text):
    return (date.fromisoformat(text)-date(1970, 1, 1)).days*b.DAY


def fixture(dates):
    return {s: [dict(ts=t, o="100", c="100") for t in dates] for s in b.b8.FUNDS}


class Signals(unittest.TestCase):
    def test_scores_ties_cash_and_no_own_confirmation(self):
        def pick(spy, qqq, tlt, rule=CROSS):
            series = {s: [100] + [500]*251 + [price, 9999]
                      for s, price in zip(("SPY", "QQQ", "TLT"), (spy, qqq, tlt), strict=True)}
            return trial.monthly(series, 253, rule)
        self.assertEqual(pick(90, 50, 110), "QQQ")  # exactly equal positive scores
        self.assertEqual(pick(90, 50, 110-F(1, 10**60)), "TLT")
        self.assertEqual(pick(90, 120, 75), "TLT")
        self.assertEqual(pick(90, 120, 75, OWN), "QQQ")
        self.assertEqual(pick(120, 95, 110, OWN), "TLT")
        self.assertIsNone(pick(100, 200, 100))
        self.assertIsNone(pick(110, 70, 90, OWN))
        with self.assertRaises(ValueError):
            trial.monthly({}, 252, CROSS)

    def test_month_end_is_last_traded_close_and_future_marks_are_irrelevant(self):
        friday = day("2021-07-30")
        dates = [friday - n*b.DAY for n in range(252, -1, -1)]
        dates += [day("2021-08-02"), day("2021-08-03"), day("2021-08-04"),
                  day("2021-08-31"), day("2021-09-01"), day("2021-09-02")]
        panel = fixture(dates)
        panel["SPY"][252]["c"] = "85"
        panel["TLT"][252]["c"] = "70"
        calendar, plans, falling = trial.schedules(panel)
        self.assertEqual(plans[CROSS], {253: "TLT", 257: None})
        self.assertEqual(plans[OWN], {253: None, 257: None})
        self.assertEqual(falling[253], F(-3, 10))
        for lag in (0, 1):
            result = trial.replay(panel, calendar, plans[CROSS], falling, 10, lag)
            self.assertEqual(result.declining_entries, [(friday, dates[253+lag], F(-3, 10))])
            self.assertEqual([e[0] for e in result.changes], [dates[253+lag], dates[257+lag]])
            self.assertEqual(result.nav[252+lag], 500)
            self.assertEqual(result.nav[253+lag], 275+F(225000, 1001))
        for rows in panel.values():
            rows[253]["c"] = "100000"
        self.assertEqual(trial.schedules(panel)[1][CROSS][253], "TLT")

    def test_wrong_calendar_fails_before_scoring(self):
        dates = list(range(b.END-300*b.DAY, b.END, b.DAY))
        with self.assertRaisesRegex(ValueError, "session pin"):
            trial.campaign(fixture(dates))
        for wrong in (dates + [b.END], dates + dates[-1:], dates[::-1]):
            with self.assertRaisesRegex(ValueError, "cutoff or alignment"):
                trial.schedules(fixture(wrong))
        bad = fixture(dates)
        bad["SMH"][1]["ts"] += b.DAY
        with self.assertRaises(ValueError):
            trial.schedules(bad)


class Accounting(unittest.TestCase):
    def setUp(self):
        self.dates = tuple(day("2021-12-30")+i*b.DAY for i in range(6))
        self.panel = fixture(self.dates)

    def run_book(self, plan, lag=0):
        return trial.replay(self.panel, self.dates, plan, {}, 10, lag)

    def test_switch_charges_both_sides_and_terminal_is_separate(self):
        self.panel["QQQ"][2]["o"] = "125"
        self.panel["QQQ"][3]["o"] = "150"
        path = self.run_book({1: "QQQ", 2: "QQQ", 3: "TLT", 5: "QQQ"})
        size = F(225000, 1001)
        self.assertEqual(path.nav[2], 275+size*F(5, 4))
        self.assertEqual(path.nav[3], 275+size*F(3, 2)*F(999, 1000)-size/1000)
        self.assertEqual(path.nav[5], path.nav[3]-size/1000)
        row = trial.summarize(self.dates, path, 0, 5)
        self.assertEqual((row["entries"], row["trades"], row["terminal_exits"]), (2, 2, 1))
        self.assertEqual(F(row["fees_usd"]), size*F(9, 2000))
        self.assertEqual(row["scheduled_switches"], {"2021": 1, "2022": 1})
        bear = trial.summarize(self.dates, path, 1, 5)
        self.assertEqual(F(bear["net"]), path.nav[5]/path.nav[1]-1)
        self.assertEqual(bear["entries"], 1)
        self.assertEqual(bear["trades"], 2)  # Includes the carried position's sale.

    def test_delay_moves_exit_and_entry_by_one_open(self):
        plan = {1: "QQQ", 3: None}
        self.panel["QQQ"][2]["o"] = "110"
        self.panel["QQQ"][4]["o"] = "120"
        now, late = self.run_book(plan), self.run_book(plan, 1)
        self.assertEqual([x[0] for x in now.changes], [self.dates[1], self.dates[3]])
        self.assertEqual([x[0] for x in late.changes], [self.dates[2], self.dates[4]])
        self.assertEqual(now.nav[-1], 275+F(225*999, 1001))
        self.assertEqual(late.nav[-1], 275+F(225*999, 1001)*F(12, 11))

    def test_floor_does_not_block_exit_and_dust_is_not_cash(self):
        self.panel["QQQ"][2]["o"] = "30"
        path = self.run_book({1: "QQQ", 2: "TLT"})
        self.assertEqual(path.refusals, [self.dates[2]])
        self.assertEqual(path.changes[1][1:3], ("QQQ", None))
        self.assertEqual(path.nav[-1], 275+F(225*999, 1001)*F(3, 10))
        self.panel["QQQ"][2]["o"] = "1"
        path = self.run_book({1: "QQQ", 2: "TLT"})
        self.assertEqual(path.dust, [self.dates[2]])
        self.assertEqual(path.nav[2], 275+F(2250, 1001))
        self.assertEqual(path.changes[-1][1:3], ("QQQ", None))

    def test_episode_receipts_never_gate_breakers(self):
        path = trial.Path(nav=list(map(F, [500, 425, 424, 500, 425, 450])))
        row = trial.summarize(self.dates, path, 0, 5)
        self.assertEqual(row["hard"]["count"], 2)
        self.assertEqual(row["peak"]["count"], 2)
        self.assertEqual([e["depth"] for e in row["episodes"]], ["19/125", "3/20"])
        with patch.object(trial, "drawdown_episodes", return_value=()):
            without = trial.summarize(self.dates, path, 0, 5)
        self.assertEqual(without, dict(row, episodes=[]))


class Screen(unittest.TestCase):
    def test_exact_gate_boundaries_and_each_control(self):
        good = dict(net="1/20", max_dd="1/10", hard={"count": 0}, peak={"count": 0},
                    trades=12, scheduled_switches={"2022": 12}, dust=[])
        controls = {s: dict(net="1/25", max_dd="1/10") for s in (OWN, LOW)}

        def reject(row=good, bear=good, delayed=True, **bench):
            return trial.reject({CROSS: row, **controls, **bench}, {CROSS: bear}, delayed)

        self.assertEqual(reject(), [])
        for field, value, reason in (("trades", 11, "fewer_than_12_completed_trades"),
                                     ("scheduled_switches", {"2022": 13}, "annual_switch_limit"),
                                     ("net", "0", "nonpositive_delayed_2x"),
                                     ("hard", {"count": 1}, "full_breaker"),
                                     ("peak", {"count": 1}, "full_breaker"),
                                     ("dust", ["2022-02-02"], "full_dust"),
                                     ("max_dd", "3/20", "full_drawdown")):
            self.assertIn(reason, reject(dict(good, **{field: value})))
        self.assertNotIn("nonpositive_delayed_2x", reject(dict(good, net="0"), delayed=False))
        self.assertIn("2022_breaker", reject(bear=dict(good, peak={"count": 1})))
        self.assertIn("2022_drawdown", reject(bear=dict(good, max_dd="3/20")))
        self.assertIn("2022_dust", reject(bear=dict(good, dust=["2022-02-02"])))
        for rule in controls:
            for control in (good, dict(net="0", max_dd=str(F(1, 10)-F(1, 10**50)))):
                self.assertEqual(reject(**{rule: control}), ["no_dominance_vs_"+rule])

    def test_single_macro_pin_only_and_cutoff_before_payloads(self):
        with TemporaryDirectory() as tmp:
            root = Path(tmp)
            manifest = root/"manifest.json"
            manifest.touch(mode=0o600)
            manifest.write_text(json.dumps(dict(manifest={}, sha256=b.b8.PIN)))
            with patch.object(b.b7, "directory", return_value=nullcontext(root)) as opened, \
                    patch.object(b.b8, "preflight", side_effect=AssertionError("combined catalog")), \
                    patch.object(b.b8, "macro") as payloads:
                with self.assertRaisesRegex(ValueError, "pin mismatch"):
                    trial.inputs()
                opened.assert_called_once_with(b.b7.BASE/"trainval-macro-etf-6-1d")
                meta = dict(end=b.END, end_exclusive_utc="2025-09-11T00:00:00Z", timeframe="1d",
                            holdout_materialized=False, sessions=[b.END])
                with patch.object(b.b8, "macro_header", return_value=meta):
                    with self.assertRaisesRegex(ValueError, "unsafe macro cutoff"):
                        trial.inputs()
                payloads.assert_not_called()
        with self.assertRaises(PermissionError):
            b.offline("socket.connect", ())

    def test_published_cost_matrix_and_aggregate_receipts(self):
        report = json.loads(REPORT.read_text(), parse_float=lambda _: self.fail("float"))
        self.assertEqual((report["status"], report["route"], report["tier3_locked"]),
                         ("NOT_QUALIFIED", "ROUTE_SHADOW_ONLY", True))
        self.assertEqual(report["source"]["manifest"], b.b8.PIN)
        self.assertEqual(report["source"]["sessions"], b.b8.SESSION_PIN)
        self.assertFalse(report["holdout_accessed"] or report["own_confirmation"])
        self.assertTrue(report["rejected"])
        self.assertEqual(len(report["cases"]), 12)
        covered = []
        for cell in report["cases"]:
            lag = cell["lag_sessions"]
            for bp, multiple in cell["base_bp_and_multiplier"]:
                self.assertEqual(bp*multiple, cell["bp_each_side"])
                covered.append((lag, bp, multiple))
            self.assertIn("fewer_than_12_completed_trades", cell["rejected_for"])
            row = cell["full"][CROSS]
            self.assertEqual((row["entries"], row["trades"]), (5, 5))
            self.assertEqual(row["declining_tlt_entries"], [
                dict(signal="2022-05-31", fill=f"2022-06-0{1+lag}", return_252="-1621/11358")])
            for window in ("full", "bear_2022"):
                rows = cell[window]
                for rule in (CROSS, OWN, LOW):
                    data = rows[rule]
                    self.assertEqual(max(F(e["depth"]) for e in data["episodes"]), F(data["max_dd"]))
                    self.assertFalse(data["dust"] or data["floor_refusals"])
                for control in (OWN, LOW):
                    self.assertEqual(rows["vs"][control], trial.comparison(rows[CROSS], rows[control]))
                    self.assertEqual(rows["vs"][control]["improved"], window == "bear_2022" and control == OWN)
        self.assertCountEqual(covered, [(lag, bp, k) for lag in (0, 1)
                                        for bp in (5, 10, 15) for k in (1, 2, 3)])


if __name__ == "__main__":
    unittest.main()
