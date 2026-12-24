"""Synthetic checks and the published aggregate report only. No private inputs."""
from fractions import Fraction as F
import json
from pathlib import Path
from itertools import product
import unittest
from unittest.mock import patch

from research.campaigns import batch20_spyscale_barbell_plateau_trainval as bench

b = bench.b


def bars(dates, opens):
    return [{"ts": t, "o": str(p), "c": str(p)} for t, p in zip(dates, opens, strict=True)]


class Batch20(unittest.TestCase):
    def test_cutoff_before_scoring(self):
        # A matching synthetic calendar must still obey the exclusive bound.
        sessions = b.DATES[-3:]
        panels = {v: {s: [{"ts": t} for t in b.DATES] for s in b.b7.PAIR} for v in b.VENUES}
        macro = {s: [{"ts": t} for t in sessions] for s in b.b8.FUNDS}
        with patch.object(b.b8, "SESSION_PIN", b.identity(list(sessions))):
            self.assertEqual(bench.prior.aligned(macro, panels), sessions)
            for rows in (macro["SPY"], macro["TLT"], panels["alpaca"]["ETH/USD"],
                         panels["coinbase"]["BTC/USD"]):
                rows[-1]["ts"] = b.END
                with self.assertRaisesRegex(ValueError, "cutoff or alignment"):
                    bench.campaign(macro, panels)
                rows[-1]["ts"] = sessions[-1]
        with self.assertRaisesRegex(ValueError, "cutoff"):
            bench.replay({}, (), (), (), (b.END-b.DAY, b.END), 1, 0)

    def test_override_refused_before_loader(self):
        with patch.object(bench.sys, "addaudithook") as audit, \
                patch.object(bench.sys, "argv", ["batch20", "--input"]), \
                patch.object(bench.crypto.prior, "inputs") as inputs:
            with self.assertRaisesRegex(SystemExit, "no overrides"):
                bench.main()
            audit.assert_called_once_with(b.offline)
            inputs.assert_not_called()
        with self.assertRaises(PermissionError):
            b.offline("socket.connect", ())

    def test_nearest_rank_strict_ties_and_warmup(self):
        history = list(map(F, range(252)))
        for ranks in bench.RANKS:
            lo, hi = [(252*r+99)//100-1 for r in ranks]
            self.assertEqual([bench.weight(F(x), history, ranks) for x in (lo, lo+1, hi, hi+1)],
                             [1, F(1, 2), F(1, 2), F(1, 4)])
        spy = [F(100)]*280
        spy[273] = F(200)
        weights = bench.exposures(spy)
        self.assertEqual(weights[90, 99], bench.crisis.exposure(spy))
        for row in weights.values():
            self.assertEqual(row[:274], [F(1)]*274)
            self.assertEqual(row[274], F(1, 4))
        spy[273] = F(100)
        self.assertEqual(bench.exposures(spy)[90, 99][274], 1)

    def test_breakout_uses_previous_close_even_for_lead(self):
        dates = b.DATES[:60]
        panel = {s: bars(dates, [100]*60) for s in b.b7.PAIR}
        panel["BTC/USD"][55]["c"] = "101"
        plans = bench.spot_plans(panel, dates)
        for key in ("lead", bench.CENTER[0]):
            self.assertIsNone(plans[key][55])
            self.assertEqual(plans[key][56], "BTC/USD")
        panel["BTC/USD"][56]["c"] = "1"
        for key, row in bench.spot_plans(panel, dates).items():
            self.assertEqual(row[:57], plans[key][:57])

    def test_lag_delays_name_and_scale_across_closure(self):
        dates = b.DATES[:6]
        calendar = (b.START-b.DAY, dates[1], dates[4], dates[5])
        panel = {"X": bars(calendar, [1, 1, 10, 15]), "Y": bars(calendar, [1, 1, 20, 1])}
        path, info = bench.replay(panel, calendar, ["Y", "X", "Y", "Y"],
                                  [F(1), F(1, 2), F(1, 4), F(1)], dates, 2, 1)
        rate = F(10, 10000)
        gross = F(225, 2)/(1+rate)
        self.assertEqual(path[:4], [225]*4)
        self.assertEqual(path[4], F(225, 2)+gross)
        self.assertEqual(path[5], F(225, 2)+gross*F(15, 10)*(1-rate))
        self.assertEqual(info["entries"], 1)

    def test_exact_taker_cash_and_reserve(self):
        dates = b.DATES[:4]
        panel = {"X": bars(dates, [100, 20, 25, 2])}
        for stress, lag in product((1, 2, 3), (0, 1)):
            path, info = bench.replay(panel, dates, [None, "X", "X", "X"],
                                      [F(1)]*4, dates, stress, lag, spot=True)
            rate = F(25*stress, 10000)
            gross = 225/(1+rate)
            self.assertEqual(path[1+lag], gross)
            self.assertEqual(path[-1], gross*2*(1-rate)/(20 if not lag else 25))
            self.assertEqual(info["entries"], 1)
            marks = bench.crypto.delayed.account(path, [F(225)]*4)
            self.assertEqual(marks[-1], 275+path[-1])
            self.assertTrue(all(type(x) is F for x in marks))

    def test_final_exit_cannot_write_off_dust(self):
        dates = b.DATES[:4]
        panel = {"X": bars(dates, [100, 20, 25, 1])}
        with self.assertRaisesRegex(ValueError, "dust"):
            bench.replay(panel, dates, [None, "X", "X", "X"], [F(1)]*4, dates, 1, 1, spot=True)

    def test_funded_entry_add_trim_quarter_and_conservation(self):
        sleeve = bench.Sleeve(F(1, 2000), 100, 25)
        for size in (F(1), F(1, 2), F(1), F(1, 4)):
            mark = sleeve.step({"X": F(7)}, "X", size)
            self.assertEqual(mark+sleeve.fees, 225)
            self.assertGreaterEqual(sleeve.cash, 0)
        self.assertEqual((sleeve.entries, sleeve.adds, sleeve.trims, sleeve.below_floor),
                         (1, 1, 1, 1))
        self.assertIsNone(sleeve.symbol)

    def test_strict_bands_and_free_cash(self):
        for band in (25, 50):
            sleeve = bench.Sleeve(F(0), 1, band, cash=F(band))
            sleeve.step({"X": F(1)}, "X", F(1))
            self.assertEqual((sleeve.in_band, sleeve.entries), (1, 0))
        for band, trims in ((25, 0), (0, 1)):
            sleeve = bench.Sleeve(F(0), 100, band)
            sleeve.step({"X": F(225)}, "X", F(1))
            sleeve.step({"X": F(275, 2)}, "X", F(1, 2))
            self.assertEqual(sleeve.trims, trims)
            self.assertEqual(sleeve.step({"X": F(275, 2)}, None, F(1)), F(275, 2))
        sleeve = bench.Sleeve(F(1, 400), 150, 50, cash=F(150))
        self.assertEqual(sleeve.step({"X": F(1)}, "X", F(1)), 150)
        self.assertEqual((sleeve.entries, sleeve.below_floor), (0, 1))

    def test_inclusive_episodes_strict_thresholds_and_slice_peaks(self):
        path = list(map(F, [500, 425, 420, 500, 425, 600, 510, 510, 610]))
        self.assertEqual(bench.stats(path), (F(11, 50), F(4, 25), 2, 3))
        for i in range(len(path)-1):
            for j in range(i+2, len(path)+1):
                self.assertEqual(bench.stats(path[i:j]), bench.prior.stats(path[i:j]))
        for limit in bench.LIMITS:
            for hard, peak in ((0, 0), (1, 0), (0, 1)):
                dd = F(limit, 100)
                self.assertFalse(bench.passes((0, dd, hard, peak), limit))
                self.assertEqual(bench.passes((0, dd-F(1, 10**12), hard, peak), limit),
                                 not (hard or peak))
        bounds = list(bench.prior.windows(b.DATES))
        self.assertEqual((len(bounds), bounds[0], bounds[-1]), (737, (0, 184), (736, 920)))
        row = bench.rolling([F(600), F(480)]+[F(500)]*919, bounds)
        self.assertEqual(row["breached"], 1)
        self.assertEqual(row["worst_dd"]["start"], "2023-03-05")
        self.assertEqual(row["worst_net"]["end"], "2023-09-05")

    def test_cartesian_grid_and_joint_denominator(self):
        expected = {((channel, cap), (gain, vol), (lo, hi))
                    for channel, cap, gain, vol, lo, hi in product(
                        ((44, 16), (55, 20), (66, 24)), (320, 400, 480),
                        (96, 120, 144), (16, 20, 24), (85, 90, 95), (97, 99))}
        self.assertEqual(set(bench.GRID), expected)
        self.assertEqual(len(bench.GRID), 486)
        self.assertEqual({bench.GRID[i] for i in bench.NEIGHBORS},
                         expected-{(((55, 20), 400), (120, 20), (90, 99))})
        self.assertEqual(bench.fractions({10: {0}})["under_10"]["fraction"], "1/485")

    def test_published_grid_and_summary_reconcile(self):
        base = Path(__file__).resolve().parents[2]/"docs/research/batch20-spyscale-barbell-plateau"
        report = json.loads(base.with_suffix(".json").read_text())
        self.assertEqual((report["status"], report["route"], report["tier3_locked"],
                          report["end_exclusive"], report["holdout_accessed"]),
                         ("NOT_QUALIFIED", "ROUTE_SHADOW_ONLY", True, "2025-09-11", False))
        self.assertEqual(bench.markdown(report), base.with_suffix(".md").read_text())
        self.assertEqual(report["parameters"], json.loads(json.dumps(bench.GRID)))
        self.assertEqual(report["center_index"], bench.GRID.index(bench.CENTER))
        self.assertCountEqual([(x["venue"], x["stress"], x["lag"]) for x in report["cases"]],
                              product(b.VENUES, (1, 2, 3), (0, 1)))
        joint = {k: bench.NEIGHBORS.copy() for k in bench.LIMITS}
        for case in report["cases"]:
            self.assertEqual(len(case["grid"]), 486)
            scaled = case["books"]["scaled"]
            self.assertEqual(case["grid"][report["center_index"]],
                             scaled["metrics"]+[scaled[x]["entries"] for x in ("crypto", "etf")])
            for name in bench.BOOKS:
                self.assertEqual(case["books"][name]["rolling"]["count"], 737)
            for k in bench.LIMITS:
                passing = {i for i, row in enumerate(case["grid"]) if i in bench.NEIGHBORS
                           and not any(row[2:4]) and F(row[1]) < k}
                self.assertEqual(case["plateau"][f"under_{k}"]["count"], len(passing))
                joint[k] &= passing
        self.assertEqual(report["joint"], bench.fractions(joint))
