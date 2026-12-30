"""Invented clocks, survey counts and price paths only."""
from datetime import date, timedelta
from fractions import Fraction as F
import json
from math import prod
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

from research.datalake import vintage_walkforward_dsr as wf
from research.datalake.test_sloos_vintage import fixture as survey_fixture, release
from research.datalake.vintage_cftc import utc
from research.factory.ledger import digest, encode


def fixture(weeks=65):
    start = date(2021, 12, 6)
    bundle = dict(cutoff_utc="2025-09-11T00:00:00Z", holdout_materialized=False,
                  cftc=[], cpi=[], btc_opens=[], etf_opens=[])
    for i in range(-3, weeks):
        day = start + timedelta(days=7*i+1)
        bundle["cftc"].append(dict(
            contract_code="133741", contract_size_btc="5", market="BTC", trader_class="leveraged_money",
            release_kind="initial", report_date=str(day), published_utc=f"{day + timedelta(days=3)}T20:00:00Z",
            long=10 + i % 5, short=10, open_interest=100))
    for i in range(40):
        period = date(2020 + i//12, i%12+1, 1)
        known = date(2020 + (i+1)//12, (i+1)%12+1, 8)
        bundle["cpi"].append(dict(series_id="CPIAUCNS", date=str(period), realtime_start=str(known),
                                  value=str(10000 + 2*i*i), release_kind="initial"))
    for i in range(7*weeks+1):
        day = start + timedelta(days=i)
        bundle["btc_opens"].append(dict(open_utc=f"{day}T00:00:00Z", BTC=str(1000 + i + i%17)))
        if day.weekday() < 5:
            bundle["etf_opens"].append(dict(open_utc=f"{day}T14:30:00Z",
                                            GLD=str(500 + i + i%11), XLE=str(700 + i + i%13)))
    sloos = survey_fixture()
    sloos["releases"].extend([release("2022-09-30", "2022-11-01", False),
                              release("2022-12-31", "2023-02-01", False)])
    return dict(schema=wf.SCHEMA, batch21=bundle, sloos=sloos)


class WalkForward(unittest.TestCase):
    def test_contiguous_folds_exact_costs_and_weak_stress(self):
        report = wf.evaluate(fixture())
        self.assertEqual(report["disposition"], "REJECT_WEAK_OR_OVERFIT")
        self.assertIsNone(report["cumulative_trials"])
        self.assertIsNone(report["cumulative_dsr"])
        self.assertFalse(report["qualified"])
        self.assertEqual(report["synthetic_trials"], 2)
        self.assertEqual(set(report["stress"]), {"1x", "2x", "3x"})
        for name, fee in (("btc", 25), ("etf", 10)):
            previous = None
            for multiplier in (1, 2, 3):
                row = report["stress"][f"{multiplier}x"][name]
                self.assertEqual(row["side_bp"], fee * multiplier)
                self.assertGreater(F(row["fees_usd"]), 0)
                self.assertEqual(row["weeks"], 52)
                self.assertEqual(len(row["folds"]), 4)
                self.assertEqual(row["folds"][0]["start"][:10], "2022-03-07")
                for a, b in zip(row["folds"], row["folds"][1:]):
                    self.assertEqual(a["end"], b["start"])
                    self.assertLess(a["train_decisions"], b["train_decisions"])
                net = F(row["net_return"])
                self.assertEqual(prod(1 + F(x) for x in row["weekly_returns"]), 1 + net)
                self.assertEqual(prod(1 + F(x["net_return"]) for x in row["folds"]), 1 + net)
                if previous is not None:
                    self.assertLess(net, previous)
                previous = net
        self.assertAlmostEqual(report["stress"]["1x"]["btc"]["dsr"], 0.9911005176506505)
        self.assertEqual(report["stress"]["2x"]["btc"]["flags"], ["LOW_DSR"])

    def test_expanding_prefix_cannot_trade_on_future_evidence(self):
        data = fixture()
        before = wf.evaluate(data)
        for row in data["batch21"]["cftc"]:
            if row["published_utc"] >= "2022-09-06":
                row["long"] = 1
        for row in data["batch21"]["cpi"]:
            if row["realtime_start"] >= "2022-09-06":
                row["value"] = "100"
        data["sloos"]["releases"][-2]["tightened"] = 4
        for row in data["batch21"]["btc_opens"]:
            if row["open_utc"] >= "2022-09-06":
                row["BTC"] = "501"
        after = wf.evaluate(data)
        for name in ("btc", "etf"):
            first = before["stress"]["1x"][name]
            second = after["stress"]["1x"][name]
            self.assertEqual(first["folds"][:2], second["folds"][:2])
            self.assertEqual(first["weekly_returns"][:26], second["weekly_returns"][:26])
            self.assertNotEqual(first["weekly_returns"][26:], second["weekly_returns"][26:])

    def test_signal_clock_ties_and_revisions(self):
        data = fixture()
        _, positions, _, prints, surveys, _ = wf.validate(data)
        release_at = positions.releases[3].published_utc
        self.assertGreater(positions.delta(release_at), 0)
        self.assertLess(positions.delta(release_at + timedelta(microseconds=1)), 0)
        tie = utc("2022-05-02T18:00:00Z")
        self.assertIs(wf.etf_signal(tie, prints, surveys), False)
        self.assertIs(wf.etf_signal(tie + timedelta(microseconds=1), prints, surveys), True)
        self.assertIsNone(wf.etf_signal(tie, prints, []))
        self.assertIsNone(wf.etf_signal(utc("2022-07-01T14:30:00Z"), prints, surveys[:4]))
        april = next(r for r in data["batch21"]["cpi"] if r["date"] == "2022-04-01")
        april["value"] = "1"
        data["batch21"]["cpi"].append(dict(april, release_kind="revision", realtime_start="2022-05-09",
                                            value="20000"))
        _, _, _, prints, _, _ = wf.validate(data)
        self.assertTrue(wf.etf_signal(utc("2022-05-08T23:59:59Z"), prints, surveys))
        self.assertFalse(wf.etf_signal(utc("2022-05-09T00:00:00Z"), prints, surveys))
        self.assertFalse(wf.etf_signal(utc("2022-05-10T00:00:00Z"), prints, surveys))

    def test_veto_runs_count_before_coverage_and_exclude_late_starts(self):
        data = fixture(26)
        data["sloos"]["releases"][2]["tightened"] = 4
        result = wf.evaluate(data)
        self.assertEqual(result["veto_starts"], ["2021-05-03T18:00:00Z"])
        self.assertIn("INSUFFICIENT_VETO_EPISODES", result["reasons"])
        self.assertIsNone(result["stress"]["1x"]["btc"]["dsr"])

    def test_no_warmup_leakage_and_incomplete_evidence(self):
        self.assertIn("NO_FORWARD_WINDOW", wf.evaluate(fixture(13))["reasons"])
        data = fixture(27)
        data["batch21"]["cftc"] = data["batch21"]["cftc"][17:]
        book = wf.evaluate(data)["stress"]["1x"]["btc"]
        self.assertEqual([row["weeks"] for row in book["folds"]], [13, 1])
        self.assertEqual(book["folds"][0]["train_decisions"], 0)
        self.assertEqual(book["folds"][0]["active_opens"], 0)
        for key in ("cftc", "cpi", "sloos"):
            data = fixture()
            if key == "sloos":
                data[key]["releases"] = []
            else:
                data["batch21"][key] = []
            result = wf.evaluate(data)
            for tier in result["stress"].values():
                for row in tier.values():
                    self.assertEqual(row["reason"], "INCOMPLETE_RELEASE_COVERAGE")
                    self.assertIsNone(row["dsr"])

    def test_missing_calendar_or_wrong_contract_rejected_before_scoring(self):
        for field, bad in (("contract_code", "133742"), ("contract_size_btc", "0.1"),
                           ("contract_code", 133741), ("market", "ETH")):
            data = fixture(2)
            data["batch21"]["cftc"][-1][field] = bad
            with self.subTest(field=field), self.assertRaises(ValueError):
                wf.evaluate(data)
        for key in ("btc_opens", "etf_opens"):
            data = fixture(2)
            del data["batch21"][key][2]
            with self.assertRaises(ValueError):
                wf.evaluate(data)

    def test_mixed_micro_reversal_fails_before_position_normalization(self):
        packet = fixture(2)
        rows = packet["batch21"]["cftc"]
        rows[-2].update(long=0, short=0)
        rows[-1].update(long=0, short=20)
        rows.append(dict(rows[-1], contract_code="133742", contract_size_btc="0.1",
                         long=400, short=0, open_interest=1000))
        self.assertLess(F(-20, 100), 0)
        self.assertEqual(F(-20+400, 100+1000), F(19, 55))
        with patch.object(wf.batch.cftc, "parse") as parse, self.assertRaises(ValueError):
            wf.evaluate(packet)
        parse.assert_not_called()

    def test_all_cutoff_fields_even_unused_rows(self):
        for source, fields in (("btc_opens", ("open_utc",)), ("etf_opens", ("open_utc",)),
                               ("cftc", ("report_date", "published_utc")),
                               ("cpi", ("date", "realtime_start")),
                               ("sloos", ("obs_date", "known_at_utc"))):
            for field in fields:
                data = fixture(14)
                rows = data["sloos"]["releases"] if source == "sloos" else data["batch21"][source]
                rows[-1][field] = "2025-09-11" + ("T00:00:00Z" if field.endswith("_utc") else "")
                with self.subTest(source=source, field=field), self.assertRaises(ValueError):
                    wf.evaluate(data)
        for key in ("sloos", "batch21"):
            data = fixture(2)
            data[key]["holdout_materialized"] = 0
            with self.assertRaises(ValueError):
                wf.evaluate(data)

    def test_exact_round_trip_and_terminal_fee(self):
        btc = wf.validate(fixture(14))[0]
        records = [wf.batch.Open(r.at, (F(100),)) for r in btc]
        plan = dict(targets=[True]*7 + [False], folds=[dict(weeks=1)])
        for bp in (25, 50, 75):
            book, returns = wf.replay(records, plan, wf.batch.BTC, bp)
            self.assertEqual(returns, [F(-2*bp, 10000+bp)])
            self.assertEqual(F(book["fees_usd"]), -225 * returns[0])

    def test_deflation_reference_and_guards(self):
        # Closed-form two-trial example. Skew 2/sqrt(3), non-excess kurtosis 7/3.
        x = [F(i, 100) for i in [0, 0, 0, 4]*13]
        y = [F(i, 100) for i in [-2, -1, 0, 1]*13]
        result = wf.inference(dict(btc=x, etf=y), True)["btc"]
        self.assertAlmostEqual(result["weekly_sharpe"], (51/156)**0.5)
        self.assertAlmostEqual(result["skew"], 2/3**0.5)
        self.assertAlmostEqual(result["kurtosis"], 7/3)
        self.assertAlmostEqual(result["hurdle"], 0.37291204966567404)
        self.assertAlmostEqual(result["dsr"], 0.9829958454721767)
        for a, b, reason in ((x[:-1], y[:-1], "INSUFFICIENT_OBSERVATIONS"),
                             ([F(0)]*51 + [F(1)], y, "INSUFFICIENT_OBSERVATIONS"),
                             (x, x, "DUPLICATE_TRIAL"), ([F(1)]*52, y, "UNDEFINED_DISPERSION")):
            row = wf.inference(dict(btc=a, etf=b), True)["btc"]
            self.assertIsNone(row["dsr"])
            self.assertEqual(row["reason"], reason)


class Command(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)
        self.source = self.root / "synthetic.json"
        self.raw = encode(fixture())
        self.source.write_bytes(self.raw)

    def cli(self, out, pin):
        return subprocess.run([sys.executable, "-ISB", wf.__file__, "--bundle", self.source,
                               "--sha256", pin, "--out", out], capture_output=True, env={})

    def test_seal_repeatable_and_never_overwritten(self):
        a, b = self.root / "first", self.root / "second"
        for target in (a, b):
            proc = self.cli(target, digest(self.raw))
            self.assertEqual(proc.returncode, 0, proc.stderr)
            self.assertEqual({p.name for p in target.iterdir()}, {"batch21-vintage.seal.json"})
        raw = (a / wf.SEAL).read_bytes()
        self.assertEqual(raw, (b / wf.SEAL).read_bytes())
        receipt = json.loads(raw)
        self.assertTrue(receipt["tier3_locked"])
        self.assertFalse(receipt["activation"])
        self.assertEqual(receipt["route"], "ROUTE_SHADOW_ONLY")
        self.assertEqual(receipt["status"], "NOT_QUALIFIED")
        self.assertEqual(receipt["bundle_sha256"], digest(self.raw))
        self.assertEqual(receipt["evidence"], "SYNTHETIC_ONLY")
        self.assertEqual(receipt, dict(wf.evaluate(fixture()), bundle_sha256=digest(self.raw)))
        self.assertNotEqual(self.cli(a, digest(self.raw)).returncode, 0)
        self.assertEqual(raw, (a / wf.SEAL).read_bytes())

    def test_invalid_pin_schema_numbers_and_duplicate_keys(self):
        out = self.root / "result"
        for raw, pin in ((self.raw, "0"*64), (self.raw.replace(b'"long":10', b'"long":10.0'), None),
                         (self.raw.replace(b'"sloos":', b'"sloos":{},"sloos":'), None),
                         (encode(dict(fixture(2), trials=1)), None),
                         (self.raw.replace(b'133741', b'133742'), None)):
            self.source.write_bytes(raw)
            self.assertNotEqual(self.cli(out, pin or digest(raw)).returncode, 0)
            self.assertFalse(out.exists())

    def test_deny_marked_paths_before_reading(self):
        out = self.root / "result"
        for name in ("sealed-holdout", "2025/09/11", "20250911", "gelt-datalake", ".env"):
            with self.subTest(name=name), patch.object(wf.ingest, "checked") as read, self.assertRaises(ValueError):
                wf.run(self.root / name, digest(self.raw), out)
            read.assert_not_called()
        alias = self.root / "alias"
        alias.symlink_to(self.source)
        with self.assertRaises((ValueError, OSError)):
            wf.run(alias, digest(self.raw), out)
        self.assertFalse(out.exists())


if __name__ == "__main__":
    unittest.main()
