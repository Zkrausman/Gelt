"""Synthetic held-out paths. No network, model calls or trading."""
from datetime import datetime, timedelta
import json
from pathlib import Path
import random
import re
from statistics import fmean, stdev
import subprocess
import sys
import tempfile
import unittest

from research.datalake import lake
from research.monitor import _path, evaluate
from research.stats.bootstrap import samples


def rows(returns, start=0):
    origin = datetime(2020, 1, 1, tzinfo=lake.UTC)
    return [{"bar_ts": lake.stamp(origin + timedelta(days=i)), "return": r,
             "slippage_bps": 5} for i, r in enumerate(returns, start)]


def fixture(returns):
    return dict(strategy_id="synthetic", rule_digest="a"*64, mode="replay",
                backtest=rows([.01, -.01]*80), forward=rows(returns, 160))


class Monitor(unittest.TestCase):
    def test_planted_changes_and_causality(self):
        noise = [.002, -.002]*15
        data = fixture(noise + [-i*.0004 for i in range(1, 41)])
        report = evaluate(data)
        self.assertEqual(report["verdict"], "DECAY_ALERT")
        first = report["first_observed"]
        self.assertLess(first["WATCH"], first["DECAY_ALERT"])
        self.assertLessEqual(first["DECAY_ALERT"], data["forward"][65]["bar_ts"])
        # Later losses cannot rewrite an earlier alarm.
        data["forward"] = data["forward"][:66]
        self.assertEqual(evaluate(data)["first_observed"], first)
        for sign in (1, -1):
            data = fixture(noise + [sign*.04]*5)
            self.assertEqual(evaluate(data)["verdict"], "STRUCTURAL_BREAK")
        data = fixture(noise + [0]*4)
        for row in data["forward"][-4:]:
            row["slippage_bps"] = 10
        result = evaluate(data)
        self.assertEqual(result["verdict"], "WATCH")
        self.assertEqual(result["detector"]["triggers"], ["SLIPPAGE_DRIFT"])
        self.assertEqual(result["first_observed"], {"WATCH": data["forward"][-1]["bar_ts"]})

    def test_stationary_path_false_alarms(self):
        rng = random.Random(835)
        reference = [rng.gauss(.0004, .01) for _ in range(365)]
        costs = [rng.uniform(4, 6) for _ in reference]
        parameters = fmean(reference), stdev(reference), fmean(costs)
        warned = severe = 0
        for indices in samples(365, seed=108, n_boot=256, mean_block_len=10):
            path = _path([reference[i] for i in indices], [costs[i] for i in indices],
                         *parameters)
            states = {row["verdict"] for row in path}
            warned += bool(states - {"HEALTHY"})
            severe += bool(states & {"DECAY_ALERT", "STRUCTURAL_BREAK"})
        self.assertLessEqual(warned / 256, .05)
        self.assertLessEqual(severe / 256, .01)

    def test_rolling_and_confidence(self):
        data = fixture([.02, -.02]*70 + [.01]*8 + [-.01]*12)
        report = evaluate(data)
        self.assertEqual(report["detector"]["day"], 160)
        self.assertEqual(report["rolling"]["days"], 20)
        self.assertAlmostEqual(report["rolling"]["expectancy"], -.002)
        self.assertAlmostEqual(report["rolling_return_z"], -.002 / stdev([.01, -.01]*80))
        self.assertEqual(report["rolling"]["hit_rate"], .4)
        self.assertEqual(report["rolling"]["max_drawdown_days"], 12)
        bounds = report["confidence"]["forward"]
        self.assertIsNone(bounds["limitation"])
        self.assertLess(bounds["lower"], bounds["upper"])
        short = evaluate(fixture([-1, 0, .1, 0, 0]))
        self.assertEqual(short["rolling"]["max_drawdown_days"], 5)
        self.assertEqual(short["confidence"]["forward"]["limitation"], "INSUFFICIENT_SAMPLES")
        flat = evaluate(fixture([0]*160))
        self.assertEqual(flat["confidence"]["forward"]["limitation"], "ZERO_VARIANCE")
        self.assertIsNone(flat["confidence"]["forward"]["lower"])

    def test_invalid_input(self):
        for change in ({"return": True}, {"return": -1.01}, {"return": float("nan")},
                       {"slippage_bps": float("inf")}, {"bar_ts": "2020-06-09T00:00:00+00:00"},
                       {"bar_ts": "2020-06-09T12:00:00Z"}, {"extra": 1}):
            data = fixture([0]*5)
            data["forward"][0].update(change)
            with self.assertRaises(ValueError):
                evaluate(data)
        for patch in (dict(backtest=rows([0]*160)), dict(backtest=rows([0]*159)),
                      dict(forward=rows([0]*5, 159)), dict(forward=rows([0]*4, 160)),
                      dict(rule_digest=""), dict(mode="unknown")):
            with self.assertRaises(ValueError):
                evaluate(dict(fixture([0]*5), **patch))
        for offset in (-1, 1):
            data = fixture([0]*5)
            data["forward"][2]["bar_ts"] = data["forward"][2+offset]["bar_ts"]
            with self.assertRaises(ValueError):
                evaluate(data)

    def test_lifecycle_consumer_binding(self):
        source = Path("internal/lifecycle/input.go").read_text(encoding="utf-8")
        struct = source.split("type evidence struct {", 1)[1].split("}", 1)[0]
        tags = dict(re.findall(r'^\s*(\w+)\s+\S+\s+`json:"([^,"]+)', struct, re.M))
        for invalid in ("live_allocated", chr(0xd800), chr(0xdc00)):
            with self.assertRaises(ValueError):
                evaluate(dict(fixture([0]*5), strategy_id=invalid))
        for mode in ("replay", "live-forward"):
            data = dict(fixture([0]*5), strategy_id="synthetic-Δ", mode=mode)
            row, = json.loads(lake.encode(evaluate(data)))["lifecycle_evidence"]
            binding = dict(ID=data["strategy_id"], Mode=mode, Config=data["rule_digest"],
                           Bar=data["forward"][-1]["bar_ts"])
            self.assertEqual(set(row), {tags[k] for k in (*binding, "Realized", "Modeled")})
            self.assertEqual({k: row[tags[k]] for k in binding}, binding)

    def test_cli_and_lifecycle(self):
        data = fixture([.001, -.001]*10)
        with tempfile.TemporaryDirectory() as temp:
            src = Path(temp)/"daily.json"
            out = Path(temp)/"report"/"out.json"
            src.write_bytes(lake.encode(data))
            command = [sys.executable, "-B", "-m", "research.monitor",
                       "--input", src, "--out", out]
            subprocess.run(command, check=True, timeout=10)
            first = out.read_bytes()
            subprocess.run(command, check=True, timeout=10)
            self.assertEqual(out.read_bytes(), first)
            result = json.loads(first)
            self.assertEqual(result["schema"], "gelt.monitor.verdict.v1")
            self.assertEqual(result["verdict"], "HEALTHY")
            self.assertEqual(result["lifecycle_evidence"], [
                dict(strategy_id="synthetic", mode="replay", rule_digest="a"*64,
                     bar_ts=data["forward"][-1]["bar_ts"],
                     realized_slippage_bps="5.0", modeled_slippage_bps="5.0")])
            src.write_text('{"return":0,"return":1}')
            failed = subprocess.run(command, capture_output=True, timeout=10)
            self.assertEqual(failed.returncode, 2)
            self.assertIn(b"duplicate field", failed.stderr)
            self.assertEqual(out.read_bytes(), first)
