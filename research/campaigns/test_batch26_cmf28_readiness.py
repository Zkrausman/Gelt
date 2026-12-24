"""CMF28 and controls on invented prices and volumes only."""
from fractions import Fraction as F
from pathlib import Path
from tempfile import TemporaryDirectory
import unittest

from research.campaigns import batch26_cmf28_readiness as b
from research.datalake import crypto_volume_projection as p
from research.datalake.test_crypto_volume_projection import command, example
from research.factory.ledger import decode, digest, encode

BTC, ETH = "BTC/USD", "ETH/USD"
REPORT = Path(__file__).resolve().parents[2]/"docs/research/batch26-cmf28-readiness.json"


class Signals(unittest.TestCase):
    def setUp(self):
        self.source = example()
        self.rows = self.source["bars"][BTC]
        self.t = self.rows[29]["ts"]
        self.window = self.rows[:28]

    def test_weighted_and_controls_have_distinct_winners(self):
        for row in self.window:
            row.update(v="1", c="9")
        self.window[0]["o"] = "11"
        self.window[-1].update(v="81", c="11")
        self.assertEqual(b.scores(self.window, self.t), dict(
            cmf28=F(1, 2), unweighted=F(-26, 28), price_only=F(0)))
        second = example()["bars"][BTC]
        for row in second:
            row.update(c="10.25", o="10", v="1")
        self.source["bars"][ETH] = second
        _, plan = b.plans(self.source)
        self.assertEqual([plan[r][29] for r in b.RULES], [BTC, ETH, ETH])
        self.window[-1]["v"] = "1"
        _, changed = b.plans(self.source)
        self.assertEqual([changed[r][29] for r in b.RULES], [ETH, ETH, ETH])

    def test_zero_range_keeps_volume_and_neutral_is_cash(self):
        for row in self.rows:
            row.update(h="10", l="10", c="10", v="1")
        self.assertEqual(b.scores(self.window, self.t), dict.fromkeys(b.RULES, F(0)))
        _, plans = b.plans(self.source)
        self.assertTrue(all(set(plan.values()) == {None} for plan in plans.values()))
        self.window[0].update(h="11", l="9", c="9", v="27")
        self.assertEqual(b.scores(self.window, self.t)["cmf28"], F(-1, 2))
        self.assertIsNone(b.plans(self.source)[1]["cmf28"][29])

    def test_zero_absent_gap_and_undefined_are_distinct(self):
        self.window[3]["v"] = "0"
        with self.assertRaisesRegex(ValueError, "explicit zero volume"):
            b.scores(self.window, self.t)
        del self.window[3]["v"]
        with self.assertRaisesRegex(ValueError, "absent volume"):
            b.scores(self.window, self.t)
        with self.assertRaisesRegex(ValueError, "missing or extra bar"):
            b.scores(self.window[:3]+self.window[4:], self.t)
        with self.assertRaisesRegex(ValueError, "missing or misaligned bar"):
            b.scores(self.window[:3]+self.rows[4:29], self.t)
        for row in self.window:
            row["v"] = "0"
        with self.assertRaisesRegex(ValueError, "zero volume denominator"):
            b.scores(self.window, self.t)
        with self.assertRaisesRegex(ValueError, "explicit zero volume"):
            b.plans(self.source)

    def test_fixed_calendar_t_minus_two_and_lag(self):
        self.source["bars"][ETH] = example()["bars"][BTC]
        dates, before = b.plans(self.source)
        self.assertEqual(before["cmf28"][29], BTC)  # exact tie
        self.assertEqual(min(before["cmf28"]), 29)
        for row in self.rows[28:]:
            row.update(c="9", v="999999999999999999")
        _, after = b.plans(self.source)
        for rule in b.RULES:
            self.assertEqual(after[rule][29], before[rule][29])
            self.assertEqual(after[rule][30], ETH)
        for lag in (0, 1):
            run = b.replay(self.source["bars"], dates, after["cmf28"], 40, lag)
            self.assertEqual([fill[:2] for fill in run["fills"]],
                             [(BTC, dates[29+lag]), (ETH, dates[30+lag])])
            self.assertEqual(run["trips"][-1][2], dates[-1])
        with self.assertRaises(ValueError):
            b.scores(self.window, p.END)
        with self.assertRaises(ValueError):
            b.plans(example(31))


class Accounting(unittest.TestCase):
    def test_exact_floor_and_one_tick_below(self):
        source = example()
        panel = source["bars"]
        panel[ETH] = example()["bars"][BTC]
        # 225 * (1-r)/(1+r)^2 * exit/entry = 150 at 50 bp each side.
        panel[BTC][29].update(o="59700", h="59700")
        for price, expected in (("40401", 2), ("40400.999999999999999999", 1)):
            panel[BTC][30].update(o=price, h="40401")
            dates = p.validate(source)
            run = b.replay(panel, dates, {29: BTC, 30: ETH}, 50, 0)
            self.assertEqual(len(run["fills"]), expected)
            if expected == 2:
                self.assertEqual(run["fills"][-1][2], 150)

    def test_whole_bp_hurdles_bracket_exact_net(self):
        for hurdle, fee, minimum in zip(b.hurdles(), (40, 50), (232, 253), strict=True):
            self.assertEqual(hurdle["minimum_whole_gross_bp"], minimum)
            exact = F(hurdle["gross_bp"])
            self.assertTrue(minimum-1 < exact < minimum)
            self.assertEqual((10000+exact)*(10000-fee)/(10000+fee)-10000, 150)
            for gain in (minimum-1, minimum):
                source = example(32)
                rows = source["bars"][BTC]
                rows[-1].update(o="10."+str(gain), c="10")
                dates, plans = b.plans(source)
                run = b.replay(source["bars"], dates, plans["cmf28"], fee, 1)
                self.assertEqual(len(run["trips"]), 1)
                _, _, _, gross, net = run["trips"][0]
                self.assertEqual(gross, gain)
                self.assertEqual(net >= 150, gain == minimum)
                self.assertEqual(run["cash"], 225*(1+net/10000))
                self.assertEqual(run["fills"][0][2], F(2250000, 10000+fee))
                self.assertEqual(run["fees"], (225+run["cash"]*F(10000+fee, 10000-fee))
                                 * F(fee, 10000+fee))

    def test_cap_floor_and_cash_after_exit(self):
        source = example()
        panel = source["bars"]
        panel[ETH] = example()["bars"][BTC]
        for price, fills in (("6", 1), ("7", 2), ("20", 2)):
            panel[BTC][30].update(o=price, h="20", l="6")
            dates = p.validate(source)
            run = b.replay(panel, dates, {29: BTC, 30: ETH, 31: None}, 50, 0)
            self.assertEqual(len(run["fills"]), fills)
            self.assertEqual(run["refused"], [dates[30]] if fills == 1 else [])
            for _, _, size in run["fills"]:
                self.assertGreaterEqual(size, 150)
                self.assertLessEqual(size*F(10050, 10000), 225)
            self.assertEqual(run["trips"][0][2], dates[30])
            self.assertTrue(run["cash"] > 0)


class Readiness(unittest.TestCase):
    def test_no_arguments_never_loads_a_cache(self):
        result = command(b.__name__)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(result.stdout, REPORT.read_bytes())
        report = decode(result.stdout)
        self.assertEqual(report["readiness"], "AWAITING_VOLUME_PROJECTION")
        self.assertFalse(report["inputs_loaded"] or report["holdout_accessed"])
        self.assertIsNone(report["historical_results"])
        self.assertEqual(report["route"], "ROUTE_SHADOW_ONLY")
        self.assertEqual(report["status"], "NOT_QUALIFIED")
        self.assertIs(report["tier3_locked"], True)
        self.assertIs(report["holdout_materialized"], False)

    def test_projector_to_read_only_cli(self):
        with TemporaryDirectory() as tmp:
            for venue in ("coinbase", "alpaca"):
                out = Path(tmp).resolve()/("volume-"+venue)
                raw = encode(example(venue=venue))
                published = command(p.__name__, "--source-sha256", digest(raw), "--out", out, raw=raw)
                self.assertEqual(published.returncode, 0, published.stderr)
                pin = decode(published.stdout)["manifest_sha256"]
                saved = {f: (f.read_bytes(), f.stat().st_ctime_ns) for f in out.iterdir()}
                result = command(b.__name__, "--projection", out, "--manifest-sha256", pin)
                self.assertEqual(result.returncode, 0, result.stderr)
                report = decode(result.stdout)
                self.assertIsNone(report["historical_results"])
                self.assertEqual(report["readiness"], "AWAITING_VOLUME_PROJECTION")
                dry = report["dry_run"]
                self.assertEqual((dry["venue"], dry["evidence"]), (venue, "SUPPLIED_UNVERIFIED"))
                self.assertEqual(len(dry["cases"]), 12)
                self.assertTrue(all(c["completed"] == 1 for c in dry["cases"]))
                self.assertNotIn(b'"bars"', result.stdout)
                for args in (("--projection", out), ("--manifest-sha256", pin),
                             ("--projection", out, "--manifest-sha256", "0"*64)):
                    bad = command(b.__name__, *args)
                    self.assertEqual(bad.returncode, 1)
                    self.assertFalse(bad.stdout)
                    self.assertNotIn(str(out).encode(), bad.stderr)
                self.assertEqual(saved, {f: (f.read_bytes(), f.stat().st_ctime_ns) for f in out.iterdir()})
