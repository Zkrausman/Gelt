"""Synthetic daily fixtures only. No cache, raw data paths or external services."""
from datetime import date, timedelta
from decimal import localcontext
from io import BytesIO, StringIO, TextIOWrapper
import json
from math import sqrt
from statistics import NormalDist
import subprocess
import sys
import unittest
from unittest.mock import patch

from research.portfolio import orthogonal_gate as gate


LEAD = [-4, 2, 1, -1, 5] * 4
DIVERSE = [0, -1, 3, 2, 1] * 4


def series(percent):
    start = date(2025, 9, 11) - timedelta(days=len(percent))
    return [{"timestamp": (start + timedelta(days=i)).isoformat() + "T00:00:00Z", "return": x/100}
            for i, x in enumerate(percent)]


def request(xs=DIVERSE, lead=LEAD, trials=1):
    return dict(lead=series(lead), candidates={"test": series(xs)}, trials=trials)


def candidate(*args, **kwargs):
    return gate.evaluate(request(*args, **kwargs))["candidates"]["test"]


def cli(raw):
    stdin = TextIOWrapper(BytesIO(raw))
    with patch.multiple(sys, argv=["orthogonal_gate.py"], stdin=stdin, stdout=StringIO(), stderr=StringIO()):
        code = gate.main()
        return code, sys.stdout.getvalue(), sys.stderr.getvalue()


class OrthogonalGate(unittest.TestCase):
    def test_real_cli_and_frozen_input(self):
        packet = request()
        raw = json.dumps(packet).encode()
        with localcontext() as ctx:
            ctx.prec = 5
            report = gate.evaluate(packet)
        self.assertEqual(raw, json.dumps(packet).encode())
        self.assertEqual(report["schema"], "gelt.research.orthogonal_gate.v1")
        self.assertEqual(report["disposition"], "ELIGIBLE_ORTHOGONAL")
        self.assertEqual(report["end"], "2025-09-10")
        command = [sys.executable, "-IS", gate.__file__]
        result = subprocess.run(command, input=raw, capture_output=True, check=True)
        self.assertEqual(result.stderr, b"")
        self.assertEqual(json.loads(result.stdout), report)
        self.assertEqual(result.stdout.decode(), cli(raw)[1])
        packet["candidates"]["test"][-1]["timestamp"] = "2025-09-11T00:00:00Z"
        bad = subprocess.run(command, input=json.dumps(packet).encode(), capture_output=True)
        self.assertEqual((bad.returncode, bad.stdout), (2, b""))
        self.assertNotIn(b"2025", bad.stderr)

    def test_cutoff_precedes_any_scoring_or_width_verdict(self):
        for stamp in ("2025-09-11", "2025-09-11T00:00:00Z", "2025-09-11T00:00:01Z",
                      "2025-09-10T23:00:00-01:00", "2025-09-10T12:00:00", "2025-02-29"):
            for key in ("lead", "test"):
                packet = dict(request(trials=12), batch_width=9)
                rows = packet["lead"] if key == "lead" else packet["candidates"][key]
                rows[-1]["timestamp"] = stamp
                with self.subTest(stamp=stamp, key=key), self.assertRaises(ValueError):
                    gate.evaluate(packet)
                self.assertEqual(cli(json.dumps(packet).encode())[:2], (2, ""))
        packet = request()
        for rows in (packet["lead"], packet["candidates"]["test"]):
            rows.append({"timestamp": "2025-09-11T00:00:00Z", "return": 0})
        self.assertEqual(cli(json.dumps(packet).encode())[:2], (2, ""))

    def test_shared_trading_sessions_across_weekend(self):
        packet = request(DIVERSE[:5], LEAD[:5])
        dates = ["2025-09-04", "2025-09-05", "2025-09-08", "2025-09-09", "2025-09-10"]
        for rows in (packet["lead"], packet["candidates"]["test"]):
            for row, day in zip(rows, dates, strict=True):
                row["timestamp"] = day
        report = gate.evaluate(packet)
        self.assertEqual(report["days"], 5)
        self.assertEqual(report["candidates"]["test"], candidate(DIVERSE[:5], LEAD[:5]))
        result = subprocess.run([sys.executable, "-IS", gate.__file__], input=json.dumps(packet).encode(),
                                capture_output=True, check=True)
        self.assertEqual(json.loads(result.stdout), report)
        packet["candidates"]["test"][2]["timestamp"] = "2025-09-07"
        self.assertEqual(cli(json.dumps(packet).encode())[:2], (2, ""))

    def test_frozen_calendar_and_numbers(self):
        for change in ("duplicate", "reverse", "gap", "shift", "short", "extra"):
            packet = request()
            rows = packet["candidates"]["test"]
            if change == "duplicate":
                rows[2] = rows[1]
            elif change == "reverse":
                rows.reverse()
            elif change == "gap":
                del rows[3]
            elif change == "shift":
                rows.insert(0, {"timestamp": "2025-08-21", "return": 0})
                rows.pop()
            elif change == "short":
                rows.pop()
            else:
                rows[0]["other"] = 0
            with self.subTest(change=change), self.assertRaises(ValueError):
                gate.evaluate(packet)
        for value in (True, None, "0", -1.01, 1e13, 1e-25, float("nan"), float("inf")):
            packet = request()
            packet["lead"][0]["return"] = value
            with self.subTest(value=value), self.assertRaises(ValueError):
                gate.evaluate(packet)
            self.assertEqual(cli(json.dumps(packet).encode())[:2], (2, ""))
        raw = json.dumps(request()).encode()
        for bad in (b"", b"[]", b"\xff", b'{"trials":1,' + raw[1:],
                    raw.replace(b'"return":', b'"return":0,"return":', 1), raw + b"{}"):
            self.assertEqual(cli(bad)[:2], (2, ""))

    def test_registered_width_and_cumulative_trials(self):
        packet = dict(request(trials=200), batch_width=8)
        for n in (1, 6, 7, 8, 9):
            packet["candidates"] = {str(i): series(DIVERSE) for i in range(n)}
            packet["batch_width"] = max(8, n)
            report = gate.evaluate(packet)
            self.assertEqual(report["trials"], 200)
            if n <= 6:
                self.assertEqual(len(report["candidates"]), n)
                self.assertEqual(report["disposition"], "REJECT_DSR")
            else:
                self.assertEqual(report["disposition"], "REJECT_BATCH_TOO_WIDE")
                self.assertEqual(report["candidates"], {})
        packet = dict(request(trials=9), batch_width=9)
        self.assertEqual(gate.evaluate(packet)["disposition"], "REJECT_BATCH_TOO_WIDE")
        self.assertEqual(json.loads(cli(json.dumps(packet).encode())[1])["disposition"], "REJECT_BATCH_TOO_WIDE")
        for changes in (dict(trials=0), dict(trials=True), dict(trials=1.0), dict(trials=-1),
                        dict(trials=2**63), dict(batch_width=True), dict(batch_width=2),
                        dict(batch_width=0), dict(candidates={}), dict(candidates={"": []}),
                        dict(candidates={"a": series(LEAD), "b": series(DIVERSE)}), dict(extra=0)):
            with self.subTest(changes=changes), self.assertRaises(ValueError):
                gate.evaluate(dict(request(), **changes))

    def test_drawdown_subset_and_full_window_are_independent_vetoes(self):
        for xs, full_ok in (([0, 2, 3, 1, -1], True), ([1, 2, -1, 0, 3], False)):
            row = candidate(xs*4)
            self.assertEqual(row["drawdown_days"], 16)
            self.assertEqual(row["full"]["passes"], full_ok)
            self.assertEqual(row["drawdown"]["passes"], not full_ok)
            self.assertGreater(row["dsr"], .95)
            self.assertEqual(row["disposition"], "REJECT_CORRELATED")
        row = candidate()
        self.assertAlmostEqual(row["full"]["pearson"], .047036043419179864)
        self.assertAlmostEqual(row["full"]["spearman"], -.1)
        self.assertAlmostEqual(row["drawdown"]["pearson"], .06900655593423542)
        self.assertAlmostEqual(row["drawdown"]["spearman"], -.2)

    def test_tied_ranks_and_single_metric_veto(self):
        for xs, linear, ranked in (([0, 0, 0, 1, 1], .3801878126154979, .28867513459481287),
                                   ([1, 2, 0, 0, 1], .23111339372380282, .3689323936863109)):
            row = candidate(xs*4)
            self.assertAlmostEqual(row["full"]["pearson"], linear)
            self.assertAlmostEqual(row["full"]["spearman"], ranked)
            self.assertTrue(row["drawdown"]["passes"])
            self.assertEqual(row["disposition"], "REJECT_CORRELATED")

    def test_exact_signed_boundary(self):
        # Balanced binary margins yield (27-13)/40 = 0.35 for both coefficients.
        lead = [-2]*40 + [-1]*40
        for k in (26, 27, 28):
            row = candidate([1]*k + [2]*40 + [1]*(40-k), lead)
            for window in ("full", "drawdown"):
                self.assertAlmostEqual(row[window]["pearson"], (2*k-40)/40)
                self.assertEqual(row[window]["passes"], k < 27)
            self.assertEqual(row["disposition"], "ELIGIBLE_ORTHOGONAL" if k < 27 else "REJECT_CORRELATED")
        self.assertEqual(candidate([2]*40 + [1]*40, lead)["full"]["pearson"], -1)

    def test_undefined_correlation_fails_closed(self):
        for lead, xs in (([1, 2, 3], [3, 2, 1]), ([1, -1], [0, 1]), (LEAD, [1]*20),
                         ([-1, -1, -1], [1, 2, 3]), ([0], [0])):
            row = candidate(xs, lead)
            self.assertIsNone(row["drawdown"]["pearson"])
            self.assertIsNone(row["drawdown"]["spearman"])
            self.assertEqual(row["disposition"], "REJECT_CORRELATED")
        self.assertIsNone(candidate([0]*20)["dsr"])

    def test_reserve_drift_recovery_and_impact_sign(self):
        # 450 -> 360 -> 450 excludes the exact recovery and flat peak.
        row = candidate([0]*5, [-20, 25, 0, -10, 10])
        self.assertEqual(row["drawdown_days"], 3)
        self.assertEqual(row["max_drawdown"], dict(control=.18, mixed=.09, delta=-.09))
        # A rounded absolute NAV can put the exact recovery one ulp below its peak.
        lead = [3]*44 + [-20, 25]
        self.assertEqual(candidate(lead, lead)["drawdown_days"], 1)
        self.assertEqual(candidate([0, 0, 0], [-100, 90, 100])["drawdown_days"], 3)
        # Lead ends at 1.1 * 0.9, candidate at 1.2 * 0.5.
        row = candidate([20, -50], [10, -10])
        self.assertAlmostEqual(row["max_drawdown"]["control"], 49.5/545)
        self.assertAlmostEqual(row["max_drawdown"]["mixed"], 159.75/567.5)
        self.assertGreater(row["max_drawdown"]["delta"], 0)

    def test_dsr_daily_hurdle_and_hairline(self):
        packet = request()
        self.assertEqual(gate.evaluate(packet)["daily_dsr_hurdle"], 0)
        self.assertAlmostEqual(candidate()["daily_sharpe"], sqrt(19/40))
        self.assertAlmostEqual(candidate()["dsr"], .9980527608686189)
        report = gate.evaluate(request(trials=8))
        self.assertAlmostEqual(report["daily_dsr_hurdle"], .3347207853037934)
        self.assertAlmostEqual(report["candidates"]["test"]["dsr"], .9311849752494835)
        self.assertEqual(report["disposition"], "REJECT_DSR")
        self.assertLess(candidate(trials=10**18)["dsr"], candidate(trials=8)["dsr"])
        # Symmetric five-point distribution has population kurtosis 1.7.
        z = NormalDist().inv_cdf(.95)
        offset = z * sqrt(40/19) / sqrt(19 - .175*z*z)
        for epsilon, verdict in ((-1e-8, "REJECT_DSR"), (1e-8, "ELIGIBLE_ORTHOGONAL")):
            row = candidate([x-1+offset+epsilon for x in DIVERSE])
            self.assertEqual(row["disposition"], verdict)
            self.assertAlmostEqual(row["dsr"], .95, places=7)

    def test_nonzero_skew_and_cross_trial_dispersion(self):
        # Three zeroes and one gain give skew=2/sqrt(3), kurtosis=7/3.
        packet = request([0, 0, 0, 4], [-2, -1, 0, 1], trials=2)
        packet["candidates"]["loss"] = series([0, 0, 0, -4])
        report = gate.evaluate(packet)
        sr = .5
        var = 1 - 2/sqrt(3)*sr + sr*sr/3
        hurdle = .5772156649015329 * NormalDist().inv_cdf(1-1/(2*2.718281828459045)) / sqrt(2)
        self.assertAlmostEqual(report["daily_dsr_hurdle"], hurdle)
        self.assertAlmostEqual(report["candidates"]["test"]["dsr"],
                               NormalDist().cdf((sr-hurdle)*sqrt(3/var)))

    def test_batch_disposition_and_order(self):
        packet = request(trials=3)
        packet["candidates"]["weak"] = series([x-1 for x in DIVERSE])
        packet["candidates"]["copy"] = series(LEAD)
        first = gate.evaluate(packet)
        self.assertEqual(first["disposition"], "REJECT_CORRELATED")
        self.assertEqual(first["candidates"]["weak"]["disposition"], "REJECT_DSR")
        raw = json.dumps(packet).encode()
        packet["candidates"] = dict(reversed(packet["candidates"].items()))
        self.assertEqual(cli(raw), cli(json.dumps(packet).encode()))
        self.assertEqual(list(gate.evaluate(packet)["candidates"]), ["copy", "test", "weak"])


if __name__ == "__main__":
    unittest.main()
