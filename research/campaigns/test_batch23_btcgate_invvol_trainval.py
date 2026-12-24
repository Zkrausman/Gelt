"""Synthetic decisions and accounting, plus frozen aggregate reconciliation."""
from fractions import Fraction as F
from itertools import product
import json
from pathlib import Path
import unittest
from unittest.mock import patch

from research.campaigns import batch23_btcgate_invvol_trainval as trial

b, BTC, ETH = trial.b, trial.BTC, trial.ETH
REPORTS = Path(__file__).resolve().parents[2]/"docs/research"
EMPTY = (None, frozenset(), frozenset())


def panel(dates, symbols):
    return {s: [dict(ts=t, o="100", c="100") for t in dates] for s in symbols}


def books():
    return (trial.base.Sleeve(F(5, 10000), 100, 25),
            trial.base.Sleeve(F(25, 10000), 150, 50))


class Entry(unittest.TestCase):
    def test_prior_close_strict_threshold_and_warmup(self):
        for n in trial.SMA:
            series = [F(100)]*n+[F(9999)]
            self.assertFalse(trial.btc_up(series, n-1, n))
            self.assertFalse(trial.btc_up(series, n, n))
            series[n-1] += F(1, 10**30)
            series[n] = F(1)
            self.assertTrue(trial.btc_up(series, n, n))

    def test_veto_only_flat_eth_and_keep_normal_exit(self):
        p = panel(b.DATES[:105], (BTC, ETH))
        p[ETH][99]["c"] = "101"
        p[ETH][101]["c"] = "99"
        picks = trial.spot_choices(p)
        self.assertEqual(trial.spot_target(picks[100], None, None), ETH)
        self.assertIsNone(trial.spot_target(picks[100], None, 100))
        self.assertEqual(trial.spot_target(picks[100], ETH, 100), ETH)
        self.assertEqual(trial.spot_target(picks[101], ETH, 100), ETH)
        self.assertIsNone(trial.spot_target(picks[102], ETH, 100))
        p[BTC][99]["c"] = "100.1"
        self.assertEqual(trial.spot_target(trial.spot_choices(p)[100], None, 100), ETH)
        # A local breakout can still sit below the longer BTC average.
        p[BTC][0]["c"] = "200"
        pick = trial.spot_choices(p)[100]
        self.assertEqual(pick[0], ETH)
        self.assertIsNone(trial.spot_target(pick, None, 100))
        p[BTC][99]["c"] = "102"
        p[BTC][0]["c"] = "500"
        self.assertEqual(trial.spot_target(trial.spot_choices(p)[100], None, 100), BTC)
        p[ETH][99]["c"] = "150"
        self.assertIsNone(trial.spot_choices(p)[100][0])  # existing 4% cap still binds

    def test_lag_uses_traded_calendars(self):
        days = b.DATES[:6]
        sessions = days[1], days[4], days[5]
        signal = (ETH, frozenset(), frozenset({100}))
        choices = [signal]+[EMPTY]*5
        tape = list(trial.frames(panel(sessions, ["GLD"]), panel(days, [BTC, ETH]),
                                 sessions, days, ["GLD"]*3, choices, 1))
        self.assertEqual([r[3] for r in tape], [None]*4+["GLD"]*2)
        self.assertEqual([r[4] for r in tape], [EMPTY, signal]+[EMPTY]*4)
        _, _, events, audit, _ = trial.simulate(tape, 1, 1, 100, None, None)
        self.assertEqual([r[0] for r in events[0]], [days[4], days[5]])
        self.assertEqual((events[1], audit["eth_vetoes"]), ([], 1))
        _, _, events, _, _ = trial.simulate(tape, 1, 1, None, None, None)
        self.assertEqual([r[0] for r in events[1]], [days[1], days[5]])


class Allocation(unittest.TestCase):
    def test_inverse_standard_deviation_exact_cents(self):
        for a, z, expected in ((0, 0, 225), (1, 0, 150), (0, 1, 300), (4, 9, 270),
                               (1, 100, 300), (100, 1, 150), (4, 4, 225)):
            self.assertEqual(trial.caps(F(a), F(z)), (expected, 450-expected))
        for a, z in ((F(1), F(2)), (F(1)+F(1, 10**50), F(1))):
            x, y = trial.caps(a, z)
            self.assertEqual(x+y, 450)
            self.assertEqual((x*100).denominator, 1)
            self.assertLessEqual(x*x*a, y*y*z)
            self.assertGreater((x+F(1, 100))**2*a, (y-F(1, 100))**2*z)
        for bad in (F(-1), None, "2"):
            with self.assertRaisesRegex(ValueError, "variance"):
                trial.caps(bad, F(1))

    def test_completed_returns_only(self):
        funds = [F(225)]*23
        spot = funds.copy()
        spot[20] = F(300)
        schedule = trial.risk_schedule(funds, spot)
        self.assertEqual(schedule(20, 20), trial.EQUAL)
        self.assertEqual(schedule(21, 20), (300, 150))
        funds[21] = F(999)
        self.assertEqual(trial.risk_schedule(funds, spot)(21, 20), (300, 150))
        self.assertEqual(trial.risk_schedule(funds, spot)(22, 20), (150, 300))
        with self.assertRaisesRegex(ValueError, "control marks"):
            trial.risk_schedule(funds, [F(0)]*23)

    def test_cash_transfer_floor_and_conservation(self):
        px = ({"GLD": F(10)}, {ETH: F(20)})
        for caps in ((F(150), F(300)), (F(300), F(150))):
            pair = books()
            mark, traded, shifted = trial.execute(pair, px, ("GLD", ETH), caps, True)
            self.assertEqual(shifted, 75)
            self.assertEqual(mark+sum(x.fees for x in pair), 500)
            self.assertEqual(traded, sum(x.value(p) for x, p in zip(pair, px)))
            self.assertEqual(pair[1].below_floor, int(caps[1] == 150))
            self.assertEqual(pair[1].symbol, ETH if caps[1] == 300 else None)
            self.assertEqual(pair[0].value(px[0]), caps[0]/(1+pair[0].fee))
            final, sold, moved = trial.execute(pair, px, (None, None), caps, False)
            self.assertEqual((moved, sold), (0, traded))
            self.assertEqual(final+sum(x.fees for x in pair), 500)
            self.assertTrue(all(x.units == 0 and x.cash >= 0 for x in pair))
        with self.assertRaisesRegex(ValueError, "caps"):
            trial.execute(books(), px, (None, None), (F(301), F(149)), True)

    def test_deadbands_trims_and_add_floors(self):
        px = ({"GLD": F(1)}, {ETH: F(1)})
        pair = books()
        for s, name in zip(pair, ("GLD", ETH)):
            s.units, s.symbol = F(225+s.band), name
        _, gross, _ = trial.execute(pair, px, ("GLD", ETH), trial.EQUAL, True)
        self.assertEqual(gross, 0)
        for s in pair:
            s.units += 1
        _, gross, _ = trial.execute(pair, px, ("GLD", ETH), trial.EQUAL, True)
        self.assertEqual(gross, 77)
        self.assertTrue(all(s.trims == 1 and s.units == 225 for s in pair))
        for s in pair:
            s.units -= s.floor
        _, gross, _ = trial.execute(pair, px, ("GLD", ETH), trial.EQUAL, True)
        self.assertEqual(gross, 0)  # fees would put each add below the entry floor
        self.assertTrue(all(s.below_floor == 1 for s in pair))
        for s in pair:
            s.units -= 1
        _, gross, _ = trial.execute(pair, px, ("GLD", ETH), trial.EQUAL, True)
        self.assertGreater(gross, 250)
        self.assertTrue(all(s.adds == 1 for s in pair))

    def test_donor_only_moves_idle_cash_and_never_the_reserve(self):
        pair = books()
        pair[0].cash = F(10)
        pair[0].units, pair[0].symbol = F(170), "GLD"
        pair[1].cash = F(280)
        px = ({"GLD": F(1)}, {ETH: F(1)})
        mark, gross, shifted = trial.execute(pair, px, ("GLD", ETH), (F(150), F(300)), True)
        self.assertEqual((shifted, pair[0].units, pair[0].cash), (10, 170, 0))
        self.assertEqual(gross, F(290)/(1+pair[1].fee))
        self.assertEqual(mark+pair[1].fees, 510)
        self.assertEqual(mark-pair[0].units-pair[1].units, 50)

    def test_unfunded_entry_cannot_become_a_phantom_holding(self):
        tape = []
        for i, ts in enumerate(b.DATES[:25]):
            signal = (ETH, frozenset(), frozenset()) if i == 21 else EMPTY
            tape.append((ts, ({}, {ETH: F(100)}), True, None, signal))
        # At the next open the cap recovers but there is no fresh breakout.
        schedule = lambda i, n: (F(300), F(150)) if i == 21 else trial.EQUAL
        path, pair, events, audit, gross = trial.simulate(tape, 1, 0, 100, 20, schedule)
        self.assertEqual((audit["changes"], pair[1].below_floor), (2, 1))
        self.assertEqual((path, events, gross), ([500]*25, ([], []), 0))

    def test_unchanged_target_still_rebalances_beyond_band_at_high(self):
        prices = [F(1), F(2)]+[F(201, 100)]*19+[F(21, 10), F(27, 10), F(27, 10)]
        tape = [(b.DATES[i], ({"GLD": px}, {}), True, "GLD" if i else None, EMPTY)
                for i, px in enumerate(prices)]
        path, pair, _, audit, _ = trial.simulate(
            tape, 1, 0, None, 20, lambda i, n: (F(150), F(300)))
        # Day 21 trims to $150. Day 22 exceeds the same target by $300/7.
        self.assertEqual((audit["changes"], pair[0].trims), (1, 2))
        self.assertEqual(path[22]-path[21], F(300, 7)*(1-pair[0].fee))
        self.assertEqual(path[22]-path[23], 150*pair[0].fee)

    def test_freeze_on_decision_and_fill_even_with_lag(self):
        # First eligible open at 22. Then a new high, gap down, recovery,
        # another high and finally a normal exit in drawdown.
        tape = []
        for i, ts in enumerate(b.DATES[:30]):
            px = {23: 120, 24: 80, 25: 130, 26: 140, 27: 150, 28: 90}.get(i, 100)
            signal = (BTC, frozenset(), frozenset()) if i == 22 else EMPTY
            if i == 28:
                signal = (None, frozenset({BTC}), frozenset())
            tape.append((ts, ({}, {BTC: F(px)}), True, None, signal))
        called = []

        def schedule(i, n):
            called.append((i, n))
            return (F(150), F(300)) if i == 21 else trial.EQUAL

        path, pair, events, audit, _ = trial.simulate(tape, 1, 1, 100, 20, schedule)
        self.assertEqual(called, [(21, 20), (26, 20)])
        self.assertEqual((audit["changes"], audit["drawdown_freezes"]), (2, 5))
        self.assertEqual(path[24], 200+F(300, 1)/(1+pair[1].fee)*F(4, 5))
        self.assertEqual(pair[1].trims, 1)
        self.assertEqual([e[0] for e in events[1]], [b.DATES[22], b.DATES[28]])
        self.assertEqual(path[-1], path[-2])
        self.assertTrue(all(type(x) is F for x in path))


class Audit(unittest.TestCase):
    def test_hard_and_peak_are_inclusive_recurring_episodes(self):
        path = list(map(F, [500, 425, 424, 500, 600, 510, 425, 600]))
        bounds = [(0, 1), (3, 5), (4, 7)]
        self.assertEqual(trial.base.stats(path), (F(1, 5), F(7, 24), 2, 2))
        rows = list(trial.last.slices(path, bounds))
        self.assertEqual(rows[0], (F(-3, 20), F(3, 20), True, True))
        self.assertEqual(rows[1], (F(1, 50), F(3, 20), False, True))
        self.assertEqual(rows[2], (F(0), F(7, 24), True, True))

    def test_alignment_cutoff_and_no_external_overrides(self):
        sessions = b.DATES[-3:]
        macro = panel(sessions, b.b8.FUNDS)
        panels = {v: panel(b.DATES, (BTC, ETH)) for v in b.VENUES}
        with patch.object(b.b8, "SESSION_PIN", b.identity(list(sessions))):
            self.assertEqual(trial.prior.aligned(macro, panels), sessions)
            for rows in (macro["SPY"], macro["GLD"], panels["alpaca"][ETH],
                         panels["coinbase"][BTC]):
                rows[-1]["ts"] = b.END
                with self.assertRaisesRegex(ValueError, "cutoff or alignment"):
                    trial.campaign(macro, panels)
                rows[-1]["ts"] = sessions[-1]
        with patch.object(trial.sys, "argv", ["batch23", "--input"]), \
                patch.object(trial.sys, "addaudithook") as hook, \
                patch.object(trial.last.crypto.prior, "inputs") as inputs:
            with self.assertRaisesRegex(SystemExit, "no overrides"):
                trial.main()
            inputs.assert_not_called()
            hook.assert_called_once_with(b.offline)
        with self.assertRaises(PermissionError):
            b.offline("socket.connect", ())

    def test_published_matrix_and_exact_fixed_controls(self):
        report = json.loads((REPORTS/"batch23-btcgate-invvol.json").read_text(),
                            parse_float=lambda _: self.fail("binary float"))
        previous = json.loads((REPORTS/"batch22-chandelier-hysteresis.json").read_text())
        self.assertEqual((report["status"], report["route"], report["tier3_locked"],
                          report["holdout_accessed"]), ("NOT_QUALIFIED", "ROUTE_SHADOW_ONLY", True, False))
        self.assertEqual((report["start"], report["end_exclusive"], report["days"]),
                         ("2023-03-05", "2025-09-11", 921))
        self.assertEqual(report["inputs"]["source"],
                         {v: b.b7.PINS[f"trainval-{v}-1d"][0] for v in b.VENUES})
        self.assertEqual(report["inputs"]["macro"], b.b8.PIN)
        self.assertEqual(report["inputs"]["sessions"], b.b8.SESSION_PIN)
        self.assertEqual(report["inputs"]["crypto"], json.loads(json.dumps(trial.last.crypto.prior.PINS)))
        self.assertEqual(report["windows"], previous["windows"])
        self.assertEqual(len(report["windows"]), 737)
        self.assertEqual(report["grid"], [list(k) for k in product(
            (None, 80, 90, 100, 110, 120), (None, 16, 18, 20, 22, 24))])
        self.assertEqual(report["centers"], dict(zip(trial.NAMES, [0, 18, 3, 21])))

        def key(c):
            return c["venue"], c["stress"], c["lag"]

        published = {key(c): c for c in previous["cases"]}
        self.assertCountEqual(map(key, report["cases"]),
                              product(("coinbase", "alpaca"), (1, 2, 3), (0, 1)))
        for case in report["cases"]:
            old = published[key(case)]
            grid = case["grid"]
            self.assertEqual(len(grid), 36)
            control = grid[0]
            self.assertEqual(control["metrics"], old["grid"][0]["metrics"])
            for name, val in old["grid"][0]["rolling"].items():
                self.assertEqual(control["rolling"][name], val)
            for sleeve, reference in (("crypto", "spot"), ("etf", "funds")):
                for name, val in old[reference][0].items():
                    self.assertEqual(control["turnover"][sleeve][name], val)

            for idx, row in enumerate(grid):
                a = row["allocation"]
                self.assertTrue(15000 <= a["etf_min_cents"] <= 22500 <= a["etf_max_cents"] <= 30000)
                self.assertEqual(a["eth_vetoes"], 0)
                self.assertEqual(row["turnover"]["crypto"]["eth_entries"], 2)
                # The four centers also publish each individual slice.
                baseline = grid[idx % 6]
                for name in ("metrics", "turnover", "allocation", "gross_turnover_year"):
                    self.assertEqual(row[name], baseline[name])
                for name, val in row["rolling"].items():
                    self.assertEqual(val, baseline["rolling"][name])
                self.assertEqual(row["metrics"][2:], [0, 0])
                self.assertEqual(row["rolling"]["breached"], 0)
                self.assertGreater(F(row["gross_turnover_year"]), 0)
                if idx in report["centers"].values():
                    roll = row["rolling"]
                    slices = roll["slices"]
                    self.assertEqual(len(slices), 737)
                    self.assertEqual(F(roll["worst_net_pct"]), min(F(s[0]) for s in slices))
                    self.assertEqual(F(roll["worst_dd_pct"]), max(F(s[1]) for s in slices))
                    self.assertEqual(roll["breached"], sum(bool(h or p) for _, _, h, p in slices))
        split = [c["grid"][3] for c in report["cases"]]
        self.assertEqual(sum(r["higher_net"] for r in split), 5)
        self.assertEqual(sum(r["lower_dd"] for r in split), 12)
        for case in report["cases"]:
            control, split = case["grid"][0], case["grid"][3]
            self.assertGreater(F(split["gross_turnover_year"]), F(control["gross_turnover_year"]))


if __name__ == "__main__":
    unittest.main()
