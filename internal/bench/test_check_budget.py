"""Exercise the budget command against copies of the recorded baselines."""

import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

HERE = Path(__file__).resolve().parent


class BudgetTests(unittest.TestCase):
    def setUp(self):
        self.data = json.loads((HERE / "baseline.json").read_text(encoding="utf-8"))
        self.row = self.data["results"][0]

    def expect(self, code, *args):
        with tempfile.TemporaryDirectory() as root:
            candidate = Path(root) / "candidate.json"
            candidate.write_text(json.dumps(self.data), encoding="utf-8")
            result = subprocess.run(
                [sys.executable, str(HERE / "check_budget.py"), str(candidate), *args],
                capture_output=True, text=True, check=False,
            )
            self.assertEqual(result.returncode, code, result.stdout + result.stderr)

    def test_both_modes(self):
        self.expect(0)
        self.data = json.loads((HERE / "baseline_full.json").read_text(encoding="utf-8"))
        self.expect(0)
        self.expect(2, "--baseline", str(HERE / "baseline.json"))

    def test_slowdown(self):
        self.row["units_per_second"] /= 3
        self.row["allocs_per_unit"] *= 20
        self.expect(0)
        self.row["units_per_second"] *= 0.99
        self.expect(1)

    def test_peak(self):
        self.row["sampled_peak_rss_bytes"] *= 3
        self.expect(0)
        self.row["sampled_peak_rss_bytes"] += 1
        self.expect(1)

    def test_retained(self):
        self.row["heap_after_gc_settled_bytes"] = 4 * max(
            self.row["heap_before_gc_settled_bytes"], self.row["heap_after_gc_settled_bytes"]
        )
        self.expect(1)

    def test_incomplete(self):
        self.data["results"].pop()
        self.expect(2)

    def test_production_rollup(self):
        row = next(r for r in self.data["results"] if r["name"] == "BenchmarkHourlyRollup50")
        row["units_per_iteration"] *= 24
        self.expect(2)
        row["units_per_iteration"] //= 24
        row["units_per_second"] /= 4
        self.expect(1)

    def test_mislabeled(self):
        self.data["full"] = True
        self.expect(2)

    def test_nonfinite(self):
        self.row["units_per_second"] = float("nan")
        self.expect(2)


if __name__ == "__main__":
    unittest.main()
