"""Synthetic daily diagnostics using the monitor's fixed bootstrap seed."""
from datetime import date, timedelta
import json
import math
import unittest

from research.monitor import evaluate


def fixture(forward, costs=2):
    def rows(values, offset, slip):
        return [{"bar_ts": str(date(2024, 1, 1) + timedelta(days=offset+i)) + "T00:00:00Z",
                 "return": value, "slippage_bps": slip} for i, value in enumerate(values)]

    return dict(strategy_id="synthetic", mode="replay", rule_digest="a" * 64,
                backtest=rows([-.01, .01] * 80, 0, 2), forward=rows(forward, 160, costs))


class MonitorEdges(unittest.TestCase):
    def test_flat_baseline_rejected(self):
        for value in (0, .01, -.01):
            data = fixture([0] * 5)
            for row in data["backtest"]:
                row["return"] = value
            with self.subTest(value=value), self.assertRaisesRegex(ValueError, "^ZERO_VARIANCE$"):
                evaluate(data)

    def test_flat_forward_has_no_interval(self):
        report = evaluate(fixture([0] * 160))
        self.assertEqual(report["confidence"]["forward"],
                         dict(limitation="ZERO_VARIANCE", lower=None, upper=None))
        self.assertEqual(report["verdict"], "HEALTHY")
        self.assertEqual(report["first_observed"], {})
        json.dumps(report, allow_nan=False)

    def test_nonfinite_inputs(self):
        for segment in ("backtest", "forward"):
            for field in ("return", "slippage_bps"):
                for bad in (math.nan, math.inf, -math.inf):
                    data = fixture([0] * 5)
                    data[segment][-1][field] = bad
                    with self.subTest(segment=segment, field=field, bad=bad):
                        with self.assertRaisesRegex(ValueError, "finite observations"):
                            evaluate(data)

    def test_reproducible_alert_at_inclusive_threshold(self):
        # Model 2 bp plus the 75% drift allowance reaches exactly 3.5 bp.
        def alert():
            return evaluate(fixture([0] * 6, costs=3.5))

        first = alert()
        self.assertEqual(first["verdict"], "WATCH")
        self.assertEqual(first["detector"]["triggers"], ["SLIPPAGE_DRIFT"])
        self.assertEqual(first["first_observed"], {"WATCH": "2024-06-13T00:00:00Z"})
        self.assertEqual(evaluate(fixture([0] * 6, costs=3.49))["verdict"], "HEALTHY")
        self.assertEqual(json.dumps(first, allow_nan=False), json.dumps(alert(), allow_nan=False))
