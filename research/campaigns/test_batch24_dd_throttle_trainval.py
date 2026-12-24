"""Synthetic clocks and exact accounting plus published aggregate controls."""
from fractions import Fraction as F
from itertools import product
import json
from pathlib import Path
import unittest
from unittest.mock import patch

from research.campaigns import batch24_dd_throttle_trainval as trial

b = trial.b
BTC, ETH = b.b7.PAIR
REPORTS = Path(__file__).resolve().parents[2]/"docs/research"


def panel(days, symbols, opens=None):
    return {s: [dict(ts=t, o=str(opens[i] if opens else 100), c="100")
                for i, t in enumerate(days)] for s in symbols}


class Guard(unittest.TestCase):
    def test_every_threshold_is_inclusive_and_recovery_is_exact(self):
        epsilon = F(1, 10**30)
        for bp in (640, 720, 800, 880, 960):
            state = trial.Throttle(bp)
            state.observe(F(300), True)
            line = 300*(1-F(bp, 10000))
            self.assertIsNone(state.observe(line+epsilon, True))
            self.assertFalse(state.active)
            self.assertEqual(state.observe(line, True), "triggers")
            self.assertTrue(state.active)
            self.assertIsNone(state.observe(300-epsilon, True))
            self.assertTrue(state.active)
            self.assertEqual(state.observe(F(300), True), "recoveries")
            self.assertFalse(state.active)
        with self.assertRaisesRegex(ValueError, "threshold"):
            trial.Throttle(799)
        with self.assertRaisesRegex(ValueError, "sleeve equity"):
            trial.Throttle(800).observe("225", True)

    def test_twenty_consecutive_flat_intervals_and_fresh_peak(self):
        state = trial.Throttle(800)
        self.assertEqual(state.observe(F(207), True), "triggers")
        for _ in range(19):
            self.assertIsNone(state.observe(F(207), False, True))
        self.assertEqual(state.flat, 19)
        state.observe(F(207), True)
        self.assertEqual(state.flat, 0)
        for _ in range(19):
            state.observe(F(207), False, True)
        self.assertTrue(state.active)
        self.assertEqual(state.observe(F(207), False, True), "timeouts")
        self.assertEqual((state.active, state.flat, state.peak), (False, 0, 207))
        self.assertIsNone(state.observe(F(206), True))
        self.assertEqual(state.observe(F(190), True), "triggers")

    def test_etf_holds_through_trigger_and_recovery(self):
        guard = trial.Throttle(800)
        book = trial.base.Sleeve(F(5, 10000), 100, 25)
        trial.trade(book, guard, {"GLD": F(100)}, "GLD")
        units, fees = book.units, book.fees
        _, notes = trial.trade(book, guard, {"GLD": F(92)}, "GLD")
        self.assertIn("triggers", notes)
        self.assertEqual((book.units, book.fees), (units, fees))
        px = {"GLD": F(90), "QQQ": F(100)}
        before = book.cash+book.value(px)
        mark, notes = trial.trade(book, guard, px, "QQQ")
        self.assertEqual(mark+book.fees-fees, before)
        self.assertIn("half_entries", notes)
        self.assertEqual(book.value(px)*(1+book.fee), F(225, 2))
        self.assertGreater(book.value(px), 100)
        units, fees = book.units, book.fees
        _, notes = trial.trade(book, guard, {"QQQ": F(130)}, "QQQ")
        self.assertIn("recoveries", notes)
        self.assertEqual((book.units, book.fees, book.adds, book.trims), (units, fees, 0, 0))
        trial.trade(book, guard, {"QQQ": F(130), "GLD": F(100)}, "GLD")
        self.assertEqual(book.units*100*(1+book.fee), 225)

    def test_realized_switch_fee_can_cross_threshold_without_touching_other_leg(self):
        guard = trial.Throttle(800)
        other = trial.Throttle(800)
        book = trial.base.Sleeve(F(1, 1000), 100, 25, cash=F(0), symbol="GLD", units=F(1))
        px = {"GLD": F(2071, 10), "TLT": F(90)}
        self.assertGreater(book.value(px), 207)
        mark, notes = trial.trade(book, guard, px, "TLT")
        self.assertEqual(notes, ["triggers", "half_entries", "active_sessions"])
        self.assertEqual(mark+book.fees, px["GLD"])
        self.assertEqual(book.value(px)*(1+book.fee), F(225, 2))
        self.assertEqual((other.active, other.peak), (False, 225))

    def test_crypto_floor_no_sale_no_phantom_trade_and_timeout(self):
        guard = trial.Throttle(800)
        book = trial.base.Sleeve(F(25, 10000), 150, 50)
        trial.trade(book, guard, {BTC: F(100)}, BTC)
        held = book.units
        trial.trade(book, guard, {BTC: F(85)}, BTC)
        self.assertEqual(book.units, held)
        cash, _ = trial.trade(book, guard, {BTC: F(85)}, None)
        self.assertEqual(guard.flat, 0)
        fees = book.fees
        for i in range(1, 20):
            mark, notes = trial.trade(book, guard, {ETH: F(100)}, ETH)
            self.assertEqual((mark, book.units, book.fees, guard.flat), (cash, 0, fees, i))
            self.assertIn("floor_skips", notes)
        _, notes = trial.trade(book, guard, {ETH: F(100)}, ETH)
        self.assertEqual(notes, ["timeouts"])
        self.assertEqual(book.symbol, ETH)
        self.assertGreaterEqual(book.units*100, 150)
        self.assertEqual(book.cash, 0)


class Clocks(unittest.TestCase):
    def test_weekends_do_not_count_and_lag_uses_next_traded_session(self):
        dates = b.DATES[:54]
        sessions = dates[1::2]
        px = [100, 100]+[80]*25
        macro = panel(sessions, ["GLD"], px)
        plan = [None]*27
        plan[0] = plan[1] = "GLD"
        plan[21] = "GLD"
        # Delay by one session. Enter at index 1, lose at 2, exit at 3.
        # The next signal fills at 22, only 19 flat trading intervals later.
        run = trial.replay(macro, sessions, plan, dates, 1, 1, 800)
        self.assertEqual([e[0] for e in run.events], [sessions[i] for i in (1, 3, 22, 23)])
        self.assertEqual(run.marks[dates.index(sessions[2])], run.marks[dates.index(sessions[2])+1])
        self.assertIn((sessions[22], "half_entries"), run.notes)
        self.assertNotIn("timeouts", [n for _, n in run.notes])
        plan[21], plan[22] = None, "GLD"
        expired = trial.replay(macro, sessions, plan, dates, 1, 1, 800)
        self.assertIn((sessions[23], "timeouts"), expired.notes)
        self.assertNotIn("half_entries", [n for _, n in expired.notes])
        self.assertEqual(expired.marks[-1]+sum(e[3] for e in expired.events),
                         225-F(45)/(1+F(5, 10000)))

    def test_lagged_crypto_veto_does_not_become_stale_entry(self):
        days = b.DATES[:30]
        data = panel(days, (BTC, ETH), [100, 100]+[80]*28)
        choices = [(None, set(), set()) for _ in days]
        choices[0] = (BTC, set(), set())
        choices[2] = (None, {BTC}, set())
        choices[3] = (ETH, set(), set())
        choices[25] = (BTC, set(), set())
        result = trial.replay(data, days, choices, days, 1, 1, 800, spot=True)
        self.assertEqual([e[:3] for e in result.events], [
            (days[1], None, BTC), (days[3], BTC, None),
            (days[26], None, BTC), (days[-1], BTC, None)])
        self.assertIn((days[4], "floor_skips"), result.notes)
        self.assertIn((days[23], "timeouts"), result.notes)
        self.assertTrue(all(type(x) is F for x in result.marks))
        data[BTC][-1]["o"] = "999"
        changed = trial.replay(data, days, choices, days, 1, 1, 800, spot=True)
        self.assertEqual(result.marks[:-1], changed.marks[:-1])
        self.assertNotEqual(result.marks[-1], changed.marks[-1])

    def test_first_stop_flattens_on_distinct_next_opens_with_fees(self):
        days = b.DATES[:6]
        sessions = days[1], days[2], days[4], days[5]
        funds = trial.replay(panel(sessions, ["GLD"], [100, 80, 90, 100]), sessions,
                             ["GLD"]*4, days, 1, 0, 800)
        choices = [(None, set(), set()) for _ in days]
        choices[1] = (BTC, set(), set())
        spot = trial.replay(panel(days, (BTC, ETH), [100, 100, 80, 85, 90, 100]), days,
                            choices, days, 1, 0, 800, spot=True)
        path = [50+x+y for x, y in zip(funds.marks, spot.marks)]
        legs = {"etf": funds, "crypto": spot}
        stop = trial.breaker(path, days, legs, 0, 50)
        self.assertEqual(stop["trip"], b.iso(days[2]))
        self.assertTrue(stop["hard"] and stop["peak"] and stop["flat"])
        self.assertEqual(stop["next_opens"], {"etf": b.iso(days[4]), "crypto": b.iso(days[3])})
        cash = 50+sum(F(225*px, 100)*(10000-bp)/(10000+bp)
                      for px, bp in ((90, 5), (85, 25)))
        self.assertEqual(stop["cash_usd"], b.decimal(int(cash*b.SCALE)))
        unfinished = trial.breaker(path[:4], days[:4], legs, 0, 50)
        self.assertIsNone(unfinished["cash_usd"])
        self.assertFalse(unfinished["flat"])
        self.assertIsNone(unfinished["next_opens"]["etf"])

    def test_repeated_episodes_and_exact_boundaries(self):
        path = list(map(F, [500, 425, 424, 600, 510, 425, 600]))
        self.assertEqual(trial.prior.stats(path), (F(1, 5), F(7, 24), 2, 2))
        self.assertEqual(list(trial.audit.slices(path, [(0, 1), (3, 4)])),
                         [(F(-3, 20), F(3, 20), True, True),
                          (F(-3, 20), F(3, 20), False, True)])

    def test_cutoff_and_input_override_fail_before_scoring(self):
        sessions = b.DATES[-3:]
        macro = panel(sessions, b.b8.FUNDS)
        panels = {venue: panel(b.DATES, (BTC, ETH)) for venue in b.VENUES}
        with patch.object(b.b8, "SESSION_PIN", b.identity(list(sessions))):
            self.assertEqual(trial.prior.aligned(macro, panels), sessions)
            for rows in (macro["SPY"], macro["GLD"], panels["alpaca"][ETH],
                         panels["coinbase"][BTC]):
                rows[-1]["ts"] = b.END
                with self.assertRaisesRegex(ValueError, "cutoff or alignment"):
                    trial.campaign(macro, panels)
                rows[-1]["ts"] = sessions[-1]
        with patch.object(trial.sys, "argv", ["batch24", "--input"]), \
                patch.object(trial.sys, "addaudithook") as hook, \
                patch.object(trial.audit.crypto.prior, "inputs") as inputs:
            with self.assertRaisesRegex(SystemExit, "no overrides"):
                trial.main()
            inputs.assert_not_called()
            hook.assert_called_once_with(b.offline)
        with self.assertRaises(PermissionError):
            b.offline("socket.connect", ())


class Published(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        def reject_float(value):
            raise ValueError(value)
        cls.report = json.loads((REPORTS/"batch24-dd-throttle.json").read_bytes(),
                                parse_float=reject_float)
        cls.fixed = json.loads((REPORTS/"batch23-btcgate-invvol.json").read_bytes())
        cls.bear = json.loads((REPORTS/"batch22-chandelier-hysteresis.json").read_bytes())

    def test_pins_grid_and_lock(self):
        r = self.report
        self.assertEqual((r["status"], r["route"], r["tier3_locked"], r["holdout_accessed"]),
                         ("NOT_QUALIFIED", "ROUTE_SHADOW_ONLY", True, False))
        self.assertEqual(r["inputs"], self.fixed["inputs"])
        self.assertEqual(r["threshold_bp"], [None, 640, 720, 800, 880, 960])
        self.assertEqual((r["flat_sessions"], r["half_usd"]), (20, "112.50"))
        self.assertEqual((r["start"], r["end_exclusive"], r["days"]),
                         ("2023-03-05", "2025-09-11", 921))
        self.assertEqual(r["windows"], self.fixed["windows"])
        self.assertEqual((len(r["windows"]), len(r["bear_windows"])), (737, 182))
        self.assertEqual(r["bear_windows"][0], ["2021-12-31", "2022-06-30"])
        self.assertEqual(r["bear_windows"][-1], ["2022-06-30", "2022-12-30"])

    def test_controls_match_both_published_histories(self):
        def key(case):
            return case.get("venue"), case["stress"], case["lag"]

        fixed = {key(c): c["grid"][0] for c in self.fixed["cases"]}
        bear = {key(c): c for c in self.bear["bear_2022"] if c["fund"] == 0}
        self.assertCountEqual(map(key, self.report["cases"]),
                              product(("coinbase", "alpaca"), (1, 2, 3), (0, 1)))
        self.assertCountEqual(map(key, self.report["bear_2022"]), product([None], (1, 2, 3), (0, 1)))
        for c in self.report["cases"]:
            row, expected = c["grid"][0], fixed[key(c)]
            self.assertEqual(row["metrics"], expected["metrics"])
            self.assertEqual(row["rolling"], expected["rolling"])
            for name in ("crypto", "etf"):
                for field in ("annualized", "count", "fees_usd", "rolling365"):
                    self.assertEqual(row["sleeves"][name][field], expected["turnover"][name][field])
        for c in self.report["bear_2022"]:
            row, expected = c["grid"][0], bear[key(c)]
            self.assertEqual(row["metrics"], expected["metrics"])
            self.assertEqual(set(row["sleeves"]), {"etf"})
            for field, val in expected["turnover"].items():
                self.assertEqual(row["sleeves"]["etf"][field], val)

    def test_every_case_and_rolling_extrema(self):
        for group, length in (("cases", 737), ("bear_2022", 182)):
            cases = self.report[group]
            for c in cases:
                self.assertEqual([r["threshold_bp"] for r in c["grid"]], self.report["threshold_bp"])
                for row in c["grid"]:
                    self.assertEqual(row["metrics"][2:], [0, 0])
                    self.assertIsNone(row["first_stop"])
                    rolling = row["rolling"]
                    self.assertEqual(rolling["breached"], 0)
                    self.assertTrue(0 <= rolling["dd_window"] < length)
                    self.assertTrue(0 <= rolling["net_window"] < length)
                    if row["threshold_bp"] in (None, 800):
                        slices = rolling["slices"]
                        self.assertEqual(len(slices), length)
                        self.assertEqual(max(F(s[1]) for s in slices), F(rolling["worst_dd_pct"]))
                        self.assertEqual(min(F(s[0]) for s in slices), F(rolling["worst_net_pct"]))
                        self.assertEqual(sum(bool(h or p) for _, _, h, p in slices), 0)
                    if "crypto" in row["sleeves"]:
                        self.assertEqual(row["sleeves"]["crypto"]["half_entries"], 0)
                    if row["threshold_bp"] is None:
                        self.assertTrue(all(s["triggers"] == 0 for s in row["sleeves"].values()))
            center = [c["grid"][3] for c in cases]
            self.assertTrue(all(r["sleeves"]["etf"]["half_entries"] > 0 for r in center))
            self.assertEqual((sum(r["higher_net"] for r in center), sum(r["lower_dd"] for r in center)),
                             (1, 6) if group == "cases" else (0, 0))


if __name__ == "__main__":
    unittest.main()
