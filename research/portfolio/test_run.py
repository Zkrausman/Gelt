import json
import subprocess
import sys
import unittest
from datetime import date, timedelta
from decimal import Decimal
from fractions import Fraction as F

from research.portfolio import run


class PortfolioTest(unittest.TestCase):
    def test_regime(self):
        d = date(2022, 1, 1)
        for close, expected in [(116, "bull"), (115, "chop"), (85, "chop"), (84, "bear")]:
            tape = {d-i*run.b.DAY: {"c": p} for i, p in [(2, close), (62, 100)]}
            self.assertEqual(run.regime(tape, d), expected)

    def test_chain(self):
        path = [("bull", F(1, 2), F(1), F(0)), ("chop", F(-1, 3), F(1), F(1))]
        paths = {k: path for k in run.NAMES}
        paths["B"] = [("bull", F(0), F(0), F(1))]*2
        rows = list(run.panel(paths, date(2022, 12, 31), 5))
        self.assertEqual(Decimal(rows[0]["net_return"]), 0)
        self.assertEqual(rows[0]["max_drawdown"], "0.333333333333")
        self.assertEqual(rows[0]["mean_cash_weight"], "0.500000000000")
        self.assertIsNone(rows[0]["correlations"]["A-B"])
        self.assertEqual(Decimal(rows[0]["correlations"]["A-C"]), 1)
        self.assertIsNone(rows[1]["sharpe"])
        self.assertEqual(run.b.encode(rows), run.b.encode(list(run.panel(paths, date(2022, 12, 31), 5))))


def series(bps):
    start = date(2024, 1, 1)
    return [{"timestamp": (start + timedelta(days=i)).isoformat(), "return": x/10000}
            for i, x in enumerate(bps)]


def batch():
    values = [-60, -160, 240, 140, 40] * 32
    return dict(lead=series([-400, 200, 100, -100, 500] * 32),
                candidates={"a": series(values), "b": series([v - 10 for v in values])},
                trials=2, n_trades={"a": 15, "b": 21})


def bench(raw):
    return subprocess.run([sys.executable, "-IBS", run.__file__, "--bench"],
                          input=raw, capture_output=True, timeout=15)


class BenchTest(unittest.TestCase):
    def test_real_cli_and_family_order(self):
        packet = batch()
        raw = json.dumps(packet).encode()
        first = bench(raw)
        self.assertEqual((first.returncode, first.stderr), (0, b""))
        report = json.loads(first.stdout)
        self.assertEqual(report, run.evaluate_bench(packet))
        self.assertEqual(json.dumps(packet).encode(), raw)
        self.assertEqual(report["family"]["candidates"], ["a", "b"])
        self.assertEqual((report["days"], report["batch_width"], report["trials"]), (160, 2, 2))
        a, b = report["candidates"].values()
        self.assertEqual((a["orthogonal_verdict"], a["reject_reasons"]), ("PASS", []))
        self.assertAlmostEqual(a["crisis_dd_corr"], .06900655593423542)
        self.assertAlmostEqual(a["cumulative_trials_dsr"], .9987138076878347)
        self.assertEqual(a["pbo_cscv"], 0)
        self.assertEqual(a["spa_pvalue"], 1/2001)
        self.assertEqual(b["spa_pvalue"], a["spa_pvalue"])
        self.assertNotEqual(a["cumulative_trials_dsr"], b["cumulative_trials_dsr"])
        packet["candidates"] = dict(reversed(packet["candidates"].items()))
        self.assertEqual(bench(json.dumps(packet).encode()).stdout, first.stdout)

    def test_crisis_only_and_exact_boundary(self):
        packet = batch()
        packet["candidates"]["a"] = series([0, 200, 300, 100, -100] * 32)
        result = bench(json.dumps(packet).encode())
        self.assertEqual(result.returncode, 0)
        row = json.loads(result.stdout)["candidates"]["a"]
        self.assertTrue(row["full_corr"]["passes"])
        self.assertGreater(row["crisis_dd_corr"], .35)
        self.assertEqual(row["reject_reasons"], ["CRISIS_DD_CORR"])
        self.assertEqual(row["orthogonal_verdict"], "REJECT")

        packet["lead"] = series([-200]*80 + [-100]*80)
        packet["candidates"]["a"] = series([100]*54 + [200]*80 + [100]*26)
        row = run.evaluate_bench(packet)["candidates"]["a"]
        self.assertEqual(row["crisis_dd_corr"], .35)
        self.assertIn("CRISIS_DD_CORR", row["reject_reasons"])

    def test_cumulative_trials_are_not_width(self):
        report = run.evaluate_bench(dict(batch(), trials=100_000, batch_width=2))
        row = report["candidates"]["a"]
        self.assertAlmostEqual(row["cumulative_trials_dsr"], .20334606894415302)
        self.assertEqual(row["reject_reasons"], ["CUMULATIVE_TRIALS_DSR"])
        self.assertEqual(row["orthogonal_verdict"], "REJECT")
        for width, reason in ((3, "INCOMPLETE_FAMILY"), (9, "REJECT_BATCH_TOO_WIDE")):
            report = run.evaluate_bench(dict(batch(), trials=100_000, batch_width=width))
            self.assertEqual(set(report["candidates"]), {"a", "b"})
            for candidate in report["candidates"].values():
                self.assertIn(reason, candidate["reject_reasons"])
                self.assertIsNone(candidate["pbo_cscv"])
                self.assertIsNone(candidate["spa_pvalue"])
                self.assertEqual(candidate["orthogonal_verdict"], "REJECT")

    def test_pbo_winner_reverses_in_every_split(self):
        packet = batch()
        # Seven blocks with +2 bp relative edge and one with -14 bp.
        # The side of the partition containing the last block always loses.
        packet["candidates"]["b"] = series([
            x + (2 if i < 140 else -14)
            for i, x in enumerate([-60, -160, 240, 140, 40] * 32)])
        report = run.evaluate_bench(packet)
        for row in report["candidates"].values():
            self.assertEqual(row["pbo_cscv"], 1)
            self.assertEqual(row["reject_reasons"], ["PBO_CSCV"])
            self.assertEqual(row["orthogonal_verdict"], "REJECT")

    def test_spa_against_cash_and_missing_evidence(self):
        packet = batch()
        for rows in packet["candidates"].values():
            for obs in rows:
                obs["return"] -= .0045
        row = run.evaluate_bench(packet)["candidates"]["a"]
        self.assertEqual(row["spa_pvalue"], 1)
        self.assertIn("SPA_PVALUE", row["reject_reasons"])
        for counts in (None, {"b": 14, "a": 15}):
            packet = batch()
            if counts is None:
                del packet["n_trades"]
            else:
                packet["n_trades"] = counts
            row = run.evaluate_bench(packet)["candidates"]["a"]
            self.assertIsNone(row["spa_pvalue"])
            self.assertEqual(row["pbo_cscv"], 0)
            self.assertEqual(row["reject_reasons"], ["SPA_INSUFFICIENT_SAMPLES"])
            self.assertEqual(row["orthogonal_verdict"], "REJECT")

    def test_no_invented_metrics(self):
        packet = batch()
        del packet["candidates"]["b"], packet["n_trades"]["b"]
        row = run.evaluate_bench(packet)["candidates"]["a"]
        self.assertIsNone(row["pbo_cscv"])
        self.assertEqual(row["reject_reasons"], ["PBO_CSCV_INSUFFICIENT_SAMPLES"])
        packet = batch()
        packet["candidates"]["b"] = series([0]*160)
        for row in run.evaluate_bench(packet)["candidates"].values():
            self.assertIsNone(row["pbo_cscv"])
            self.assertIsNone(row["spa_pvalue"])
            self.assertIn("PBO_CSCV_ZERO_VARIANCE", row["reject_reasons"])
            self.assertIn("SPA_ZERO_VARIANCE", row["reject_reasons"])
            self.assertEqual(row["orthogonal_verdict"], "REJECT")

    def test_short_shared_calendar(self):
        packet = batch()
        for path in [packet["lead"], *packet["candidates"].values()]:
            del path[5:7]
        result = bench(json.dumps(packet).encode())
        self.assertEqual(result.returncode, 0)
        report = json.loads(result.stdout)
        self.assertEqual(report["days"], 158)
        for row in report["candidates"].values():
            self.assertIsNone(row["pbo_cscv"])
            self.assertIsNone(row["spa_pvalue"])
            self.assertEqual(row["reject_reasons"],
                             ["PBO_CSCV_INSUFFICIENT_SAMPLES", "SPA_INSUFFICIENT_SAMPLES"])
            self.assertEqual(row["orthogonal_verdict"], "REJECT")

    def test_malformed_input_never_scores_a_subset(self):
        raw = json.dumps(batch()).encode()
        invalid = [b'{"trials":2,' + raw[1:], b'{}', b'[]', raw + raw]
        for changes in (dict(trials=0), dict(trials=1), dict(trials=True),
                        dict(n_trades={"a": 15}), dict(n_trades={"a": 20, "b": True})):
            invalid.append(json.dumps(dict(batch(), **changes)).encode())
        for change in ("missing", "shift", "duplicate", "cutoff", "nan", "inf", "-inf"):
            packet = batch()
            rows = packet["candidates"]["b"]
            if change == "missing":
                del rows[-1]["timestamp"]
            elif change == "shift":
                rows[-1]["timestamp"] = "2024-12-01"
            elif change == "duplicate":
                rows[-1] = rows[-2]
            elif change == "cutoff":
                for path in [packet["lead"], *packet["candidates"].values()]:
                    path[-1]["timestamp"] = "2025-09-11"
            else:
                rows[-1]["return"] = float(change)
            invalid.append(json.dumps(packet).encode())
        for i, data in enumerate(invalid):
            with self.subTest(case=i):
                result = bench(data)
                self.assertEqual((result.returncode, result.stdout), (2, b""))
                self.assertEqual(result.stderr, b"invalid bench input\n")
