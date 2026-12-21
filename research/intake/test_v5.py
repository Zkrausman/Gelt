import json
import os
from pathlib import Path
import subprocess
import sys
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parent))
import v5_hourly as v5


class Hourly(unittest.TestCase):
    def test_batch_one(self):
        ledger = dict(v5.screen())
        self.assertEqual(len(ledger), 17)
        self.assertTrue(all(ledger.values()))
        self.assertIn("walk_forward_selection", ledger["arXiv:2009.12155v1"])
        self.assertIn("asof_onchain_join", ledger["arXiv:1911.11819v2"])

    def test_exact_trace(self):
        run = subprocess.run(
            ["go", "test", "-count=1", "-v", "-run", "^TestV5Fixture$", "./pkg/rules"],
            cwd=v5.HERE.parents[1], check=True, text=True, stdout=subprocess.PIPE,
            env=dict(os.environ, GOPROXY="off", GOWORK="off", GOFLAGS="-p=2", GOMAXPROCS="2"),
            timeout=120)
        traces = {}
        for line in run.stdout.splitlines():
            if "V5TRACE " in line:
                bp, raw = line.split("V5TRACE ")[1].split(" ", 1)
                traces[int(bp)] = json.loads(raw)
        self.assertEqual(set(traces), {5, 10, 15})
        for bp, steps in traces.items():
            self.assertEqual(len(steps), 184)
            self.assertTrue(any(step["Stopped"] for step in steps))
            for i, (step, expected) in enumerate(zip(steps, v5.oracle(bp), strict=True)):
                self.assertEqual(step, expected, (bp, i+16))
