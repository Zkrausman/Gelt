"""Synthetic-only oracles for the preflight boundary, matched clocks and breaker."""
from decimal import Decimal
from fractions import Fraction as F
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory
import unittest
from unittest.mock import patch

from research.campaigns import batch11_orthogonal_bench_trainval as reference
from research.campaigns import batch26b_cmf28_real_volume as trial
from research.datalake.test_raw_volume_extract import install, sign
from research.factory.ledger import decode, identity

raw, b, split = trial.raw, trial.b, trial.split
BTC, ETH = trial.PAIR
DAY = raw.DAY


def macro_fixture(dates):
    sessions = list(range(dates[0]-130*DAY, dates[0], DAY))
    sessions.extend(t for i, t in enumerate(dates) if 1 <= i % 7 <= 5 or t == dates[-1])
    return {s: [dict(ts=t, o=str(500+i+i%3), c=str(500+i+i%3)) for i, t in enumerate(sessions)]
            for s in b.b8.FUNDS}


class Pipeline(unittest.TestCase):
    def setUp(self):
        self.enterContext(patch("socket.socket", side_effect=AssertionError("network")))
        self.home = Path(self.enterContext(TemporaryDirectory())).resolve()
        roots = {v: self.home/("raw-"+v) for v in raw.SYMBOLS}
        self.enterContext(patch.object(raw, "ROOTS", roots))
        self.enterContext(patch.object(raw, "PINS", {}))
        self.enterContext(patch.object(raw, "STAGE", self.home/"private"))
        self.references = self.enterContext(patch.object(reference, "inputs", side_effect=AssertionError("references")))

    def test_mixed_metadata_blocks_both_before_any_objects(self):
        for venue, root in raw.ROOTS.items():
            meta = install(root, venue, days=1389)
            if venue == "coinbase":
                for entry in meta["series"].values():
                    entry.update(count=921, maximum=stamp_last(), end="2025-09-11T00:00:00Z")
            raw.PINS[venue] = sign(root, meta)
        with patch.object(raw, "staged", side_effect=AssertionError("objects")), \
                patch.object(trial.macro6, "inputs", side_effect=AssertionError("macro")):
            report = trial.run()
        # Run the real entry point in a separate interpreter so its audit
        # hook stays installed for the lifetime of the command.
        script = """
import sys
from pathlib import Path
from research.campaigns import batch26b_cmf28_real_volume as trial
home, cb, ap = sys.argv[1:]
trial.raw.ROOTS = {v: Path(home)/("raw-"+v) for v in trial.raw.SYMBOLS}
trial.raw.PINS = {"coinbase": cb, "alpaca": ap}
trial.raw.STAGE = Path(home)/"private"
sys.argv = ["batch26b"]
sys.exit(trial.main())
"""
        result = subprocess.run([sys.executable, "-B", "-c", script, self.home,
                                 raw.PINS["coinbase"], raw.PINS["alpaca"]],
                                capture_output=True, timeout=10, env={"PATH": "/usr/bin:/bin"})
        self.assertEqual(result.returncode, 1)
        self.assertFalse(result.stderr)
        self.assertEqual(decode(result.stdout), report)
        self.assertEqual(report["raw_manifests"][0]["crossing_cutoff"], [])
        self.assertEqual(report["raw_manifests"][1]["crossing_cutoff"], [BTC, ETH])
        self.assertEqual(report["readiness"], raw.BLOCKED)
        self.assertIsNone(report["historical_results"])
        self.assertFalse(raw.STAGE.exists() or report["objects_opened"] or report["macro_loaded"])
        self.assertEqual(report["days"], 921)
        self.assertIs(report["tier3_locked"], True)
        self.assertIs(report["holdout_materialized"], False)
        self.assertEqual((report["route"], report["status"]), ("ROUTE_SHADOW_ONLY", "NOT_QUALIFIED"))

    def test_invalid_reference_prevents_scoring(self):
        dates = b.DATES[-80:]
        macro = macro_fixture(dates)
        pin = identity([r["ts"] for r in macro["SPY"]])
        controls = {v: {s: [dict(ts=d) for d in dates] for s in trial.PAIR} for v in raw.SYMBOLS}
        with patch.object(b, "DATES", dates), patch.object(b.b8, "SESSION_PIN", pin), \
                patch.object(raw, "preflight", return_value=({"crossing_cutoff": []}, {})), \
                patch.object(raw, "staged", return_value=({}, {})) as stage, \
                patch.object(trial.macro6, "inputs", return_value=macro), \
                patch.object(trial, "campaign", return_value={}) as score:
            for failure in (FileNotFoundError, ValueError):
                self.references.side_effect = failure("missing or untrusted reference")
                with self.assertRaises(failure):
                    trial.run()
            self.references.side_effect = None
            controls["alpaca"][ETH][-1]["ts"] += DAY
            self.references.return_value = macro, controls
            with self.assertRaisesRegex(ValueError, "alignment"):
                trial.run()
            controls["alpaca"][ETH][-1]["ts"] -= DAY
            with patch.object(trial.macro6, "inputs", return_value={}), \
                    self.assertRaisesRegex(ValueError, "macro reference mismatch"):
                trial.run()
            stage.assert_not_called()
            score.assert_not_called()

    def test_invented_projector_to_all_books(self):
        dates = b.DATES[-80:]
        self.enterContext(patch.object(raw, "START", dates[0]))
        self.enterContext(patch.object(b, "DATES", dates))
        raw.STAGE.mkdir(mode=0o700)
        for venue, root in raw.ROOTS.items():
            raw.PINS[venue] = sign(root, install(root, venue))
        macro = macro_fixture(dates)
        pin = identity([r["ts"] for r in macro["SPY"]])
        self.references.side_effect = None
        self.references.return_value = macro, {
            v: {s: [dict(ts=d) for d in dates] for s in trial.PAIR} for v in raw.SYMBOLS}
        with patch.object(b.b8, "SESSION_PIN", pin), patch.object(trial.macro6, "inputs", return_value=macro):
            report = trial.run()
        self.assertEqual(report["readiness"], "SCORED_TRAIN_VAL")
        self.assertEqual([r["required"] for r in report["projections"]], [6, 2])
        for venue, data in report["historical_results"].items():
            self.assertEqual("six_coin_sensitivity" in data, venue == "coinbase")
            self.assertEqual(len(data["standalone"]), 4)
            self.assertEqual(len(data["combined"]), 8)
            for cell in data["standalone"]:
                self.assertEqual(set(cell["books"]), {*trial.cmf.RULES, trial.BASE})
                self.assertEqual(cell["books"][trial.BASE]["trades"], 0)
                self.assertEqual(cell["books"]["cmf28"]["trades"], 1)
                self.assertLess(F(cell["books"]["cmf28"]["net"]), 0)
            for cell in data["combined"]:
                self.assertEqual(set(cell["books"]), {trial.BASE, "cmf28"})
                for result in cell["books"].values():
                    self.assertEqual(result["audit"], result["enforced"])
                    self.assertGreater(result["audit"]["etf"]["entries"], 0)


def stamp_last():
    return b.iso(raw.END-DAY)+"T00:00:00Z"


class Replay(unittest.TestCase):
    def test_long_funded_rotation_preserves_exact_receipts(self):
        dates = b.DATES
        plan = {i: trial.PAIR[i % 2] for i in range(1, len(dates)-1)}
        panel = {s: [dict(o="100.01" if i % 2 == j else "100.80")
                     for i in range(len(dates))] for j, s in enumerate(trial.PAIR)}
        result = trial.standalone(panel, dates, plan, 40, 0)
        self.assertEqual(result["trades"], 919)
        factor = F(10080*996, 10001*1004)
        depth = 1 - factor**918 * F(1000, 1004)
        fees = 225 * (1-factor**919)/(1-factor) * F(4, 1004) * (1+F(10080, 10001))
        for text, expected in ((result["net"], factor**919-1), (result["fees_usd"], fees),
                               (result["max_dd"], depth), (result["episodes"][0]["depth"], depth)):
            numerator, denominator = text.split("/")
            self.assertGreater(len(denominator), 4300)
            self.assertEqual((int(Decimal(numerator)), int(Decimal(denominator))),
                             (expected.numerator, expected.denominator))

    def test_lag_and_marked_drawdown(self):
        dates = b.DATES[-5:]
        panel = {BTC: [dict(o=str(x)) for x in (100, 100, 80, 110, 110)]}
        plan = {1: BTC, 2: BTC}
        early, late = [trial.standalone(panel, dates, plan, 40, lag) for lag in (0, 1)]
        self.assertEqual(F(early["net"]), F(110*996, 100*1004)-1)
        self.assertEqual(F(late["net"]), F(110*996, 80*1004)-1)
        self.assertEqual(early["episodes"][0], dict(peak=b.iso(dates[0]), trough=b.iso(dates[2]),
                         recovery=b.iso(dates[3]), depth=str(1-F(80*1000, 100*1004))))
        self.assertEqual(early["hurdle_hits"], 1)
        self.assertLess(F(late["max_dd"]), F(early["max_dd"]))

    def test_equal_thresholds_and_reentry_episodes(self):
        nav = list(map(F, (500, 425, 424, 501, 425, 500)))
        result = trial.metrics(nav, b.DATES[:len(nav)], True)
        self.assertEqual(result["hard"]["count"], 2)
        self.assertEqual(result["peak"]["count"], 2)
        self.assertEqual(result["episodes"][0]["depth"], "19/125")
        self.assertIsNone(result["episodes"][1]["recovery"])

    def test_breaker_waits_for_the_next_open_in_each_market(self):
        dates = b.DATES[-6:]
        tape = [(t, ({"GLD": F(100)}, {BTC: F(price)}), i in (1, 4, 5), "GLD", None)
                for i, (t, price) in enumerate(zip(dates, (100, 100, 50, 55, 125, 130)))]
        plan = {i: BTC for i in range(1, 6)}
        stop = trial.combined(tape, 1, 0, None, plan, True)
        audit = trial.combined(tape, 1, 0, None, plan, False)
        self.assertEqual(stop["first_trip"], b.iso(dates[2]))
        self.assertEqual(stop["hard"]["count"], 1)
        self.assertEqual(stop["peak"]["count"], 1)
        self.assertEqual(stop["etf"]["entries"], 1)
        self.assertEqual(stop["crypto"]["entries"], 1)
        expected = 50 + 225*F(9995, 10005) + 225*F(55*9975, 100*10025)
        self.assertEqual(F(stop["net"]), expected/500-1)
        self.assertGreater(F(audit["net"]), 0)

    def test_volcap_and_inverse_vol_match_batch23(self):
        dates = b.DATES[-90:]
        macro = macro_fixture(dates)
        sessions, picks = trial.macro6.etf.plan(macro, trial.macro6.LOW)
        panel = {s: [dict(ts=t, o=str(100+i), c=str(100+i)) for i, t in enumerate(dates)]
                 for s in trial.PAIR}
        choices = split.spot_choices(panel)
        for lag in (0, 1):
            tape = list(split.frames(macro, panel, sessions, dates, picks, choices, lag))
            for risk in (None, 20):
                def schedule(i, n):
                    self.assertGreater(i, n)
                    return F(150), F(300)
                expected, books, _, alloc, _ = split.simulate(tape, 2, lag, None, risk, schedule)
                result = trial.combined(tape, 2, lag, schedule if risk else None, None, False)
                self.assertEqual(F(result["net"]), expected[-1]/500-1)
                self.assertEqual(F(result["max_dd"]), max(b.losses(expected)))
                self.assertEqual(result["cap_changes"], alloc["changes"])
                self.assertEqual(result["cap_changes"], int(bool(risk)))
                self.assertEqual(result["crypto"], books[1].summary())
                self.assertEqual(result["crypto"]["entries"], 1)
                self.assertEqual(result["etf"], books[0].summary())
