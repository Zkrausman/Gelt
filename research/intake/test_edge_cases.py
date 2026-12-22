"""Synthetic intake validation, emission and offline reference boundaries."""
from datetime import date
from decimal import localcontext
from fractions import Fraction as F
import json
import math
from pathlib import Path
import subprocess
import socket
import sys
import unittest
from unittest.mock import patch

from research.intake import emit

# Script-local imports and benchmark precision changes must not leak to callers.
with localcontext(), patch.object(sys, "path", sys.path.copy()):
    sys.path.insert(0, str(Path(__file__).resolve().parent))
    from research.intake import paper_daily, v4_gate, v5_hourly


def packet():
    def group(signal, operator):
        return dict(asset_class="CRYPTO", intraday_only=False, signal=signal,
                    logical_op="AND", conditions=[dict(feature_key="close_return",
                                                       operator=operator, threshold=0)])

    return dict(strategy_id="fixture", revision=1, venue="alpaca", symbol="BTC/USD",
                cadence="1h", session="24x7", source_url="https://fixture.invalid/example",
                pinpoint="Section 1", hypothesis="Synthetic", invalidation="Missing sample",
                expires_at="2030-01-01T00:00:00Z", rights="synthetic-only",
                completed_bar=True, known_at="observed_at_or_before_decision",
                feature=dict(name="close_return", lookback_bars=1),
                entry=group("BUY", ">"), exit=group("SELL", "<"))


class IntakeEdges(unittest.TestCase):
    def setUp(self):
        self.enterContext(localcontext()).prec = 48
        for name in ("socket", "create_connection", "getaddrinfo"):
            self.enterContext(patch.object(socket, name, side_effect=AssertionError("offline only")))

    def test_missing_and_malformed_fields(self):
        for field in ("entry", "exit", "source_url", "feature", "rights", "completed_bar"):
            data = packet()
            del data[field]
            with self.subTest(field=field), self.assertRaisesRegex(ValueError, "packet[.]" + field):
                emit.validate(dict(packet=data))
        for revision in (True, 0, 2**32):
            with self.subTest(revision=revision), self.assertRaisesRegex(ValueError, "revision"):
                emit.validate(dict(packet=dict(packet(), revision=revision)))
        data = packet()
        data["entry"]["conditions"][0]["threshold"] = False
        with self.assertRaisesRegex(ValueError, "threshold"):
            emit.validate(dict(packet=data))

    def test_lookback_limits_and_canonical_emission(self):
        for n in (0, 8761):
            data = packet()
            data["feature"]["lookback_bars"] = n
            with self.assertRaisesRegex(ValueError, "lookback_bars"):
                emit.validate({"packet": data})
        for n in (1, 8760):
            data = dict(packet(), revision=2**32-1)
            data["feature"]["lookback_bars"] = n
            expected = json.dumps({"packet": data}, sort_keys=True, separators=(",", ":")) + "\n"
            for value in (data, dict(reversed(data.items()))):
                result = subprocess.run([sys.executable, "-IBS", emit.__file__],
                                        input=json.dumps({"packet": value}).encode(),
                                        capture_output=True, check=True, timeout=10)
                self.assertEqual(result.stdout, expected.encode())
                self.assertEqual(result.stderr, b"")

    def test_daily_timestamp_order(self):
        # paper_daily loads its daily bars through this benchmark validator.
        b = paper_daily.b
        start = date(2024, 1, 1)
        rows = [dict(t=b.stamp(start + i*b.DAY), o="2", h="3", l="1", c="2", v="1")
                for i in range(2)]
        with patch.object(b, "FIRST", start), patch.object(b, "LAST", start + b.DAY):
            gaps = []
            self.assertEqual(list(b.validate(rows, "BTC/USD", gaps)), [start, start + b.DAY])
            self.assertEqual(gaps, [])
            for bad in (rows[::-1], [rows[0], rows[0]]):
                with self.assertRaisesRegex(ValueError, "out of sequence at 1"):
                    b.validate(bad, "BTC/USD", [])

    def gate(self, turnover):
        path = [(F(i, 100), turnover) for i in (1, 2, 3, 1, 2, 3)]
        return v4_gate.qualify({5: path, 10: path}, ["bull", "bear", "chop"] * 2,
                               {"50/50": [-.1, .1] * 3}, 0, 1, "MIXED",
                               [{"Test": 0, "End": 6}])

    def test_v4_gate_exact_turnover_and_replay(self):
        cap = F(24, 365)
        first = self.gate(cap)
        self.assertEqual(first["verdict"], "PASS_RESEARCH_SCREEN")
        self.assertEqual(self.gate(cap + F(1, 10**16))["reasons"], ["ANNUAL_TURNOVER_GT_24"])
        self.assertEqual(json.dumps(first, allow_nan=False), json.dumps(self.gate(cap), allow_nan=False))

    def test_v4_inference_cutoffs(self):
        for dsr, p, errors in ((.95, .05, []),
                               (math.nextafter(.95, 0), .05, ["DSR_UNDEFINED_OR_LT_0.95"]),
                               (.95, math.nextafter(.05, 1), ["BONFERRONI_UNDEFINED_OR_GT_0.05"])):
            with self.subTest(dsr=dsr, p=p), patch.object(v4_gate, "inference", return_value=(dsr, p)):
                self.assertEqual(self.gate(F(0))["reasons"], errors)

    def test_v5_hourly_window_and_fill_bounds(self):
        opens = [row[0] for row in v5_hourly.fixture()]
        for bp in (5, 15):
            steps = list(v5_hourly.oracle(bp))
            self.assertEqual(len(steps), 184)
            self.assertEqual(steps[0]["TS"], "2025-01-01T16:00:00Z")
            self.assertEqual(steps[-1]["TS"], "2025-01-09T07:00:00Z")
            fills = [(i, row) for i, row in enumerate(steps, 16) if row["Fill"] is not None]
            self.assertEqual([i for i, _ in fills[:2]], [37, 50])
            self.assertTrue(fills[1][1]["Stopped"])
            for i, row in fills:
                side = 1 if row["Long"] else -1
                fill = opens[i] * (1 + side * F(bp, 10000))
                self.assertEqual(F(row["Fill"]), fill)
                self.assertEqual(F(row["Fee"]), fill / 400)
