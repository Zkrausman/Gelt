"""Exercise the exported bytes through the public command and lake inspector."""
import csv
import json
import math
from pathlib import Path
import re
import subprocess
import sys
import tempfile
import unittest

from research.datalake import lake
from research.stress import SCENARIOS, SYMBOLS, generate


class Stress(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)

    def run_cli(self, scenario, suffix=".json", schema="lake", seed=564, code=0):
        path = self.root / ("tape" + suffix)
        result = subprocess.run([sys.executable, "-B", "-m", "research.stress",
                                 "--scenario", scenario, "--seed", str(seed),
                                 "--schema", schema, "--out", path],
                                capture_output=True, text=True, timeout=10)
        self.assertEqual(result.returncode, code, result.stderr)
        return path.read_bytes()

    def check_rows(self, rows, scenario, symbol):
        hourly = scenario in ("outage", "stale")
        frame = "1Hour" if hourly else "1Day"
        start = lake.parse("2020-01-01T00:00:00Z")
        end = lake.parse(rows[-1]["t"]) + lake.STEPS[frame]
        previous = ""
        for row in rows:
            self.assertEqual(row["provenance"], "synthetic_stress")
            self.assertEqual(row["scenario"], scenario)
            self.assertEqual(row["symbol"], symbol)
            self.assertEqual(row["timeframe"], frame)
            self.assertRegex(row["t"], r"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:00:00Z$")
            self.assertGreater(row["t"], previous)
            previous = row["t"]
            self.assertTrue(all(math.isfinite(row[k]) and row[k] > 0 for k in "ohlcv"))
            if not row["stale"]:
                self.assertEqual(row["observed_at"], row["t"])
        gaps = [["2020-01-02T00:00:00Z", "2020-01-02T06:00:00Z"]] if scenario == "outage" else []
        self.assertEqual(lake.inspect(rows, frame, start, end, end),
                         dict(status="GAP" if gaps else "PASS", errors=[], gaps=gaps))

    def test_seeded_paths(self):
        for scenario in SCENARIOS:
            for symbol in SYMBOLS:
                for seed in (-1, 0, 564):
                    with self.subTest(scenario=scenario, symbol=symbol, seed=seed):
                        rows = generate(scenario, seed=seed, symbol=symbol)
                        self.check_rows(rows, scenario, symbol)
                        self.assertEqual(rows, generate(scenario, seed=seed, symbol=symbol))
                        self.assertNotEqual(rows, generate(scenario, seed=seed+1, symbol=symbol))

    def test_planted_events(self):
        for symbol in SYMBOLS:
            for scenario in SCENARIOS:
                rows = generate(scenario, symbol=symbol)
                before = [r for r in rows if r["phase"] == "before"][-1]
                event = [r for r in rows if r["phase"] == "event"]
                anchor = before["c"]
                if scenario == "crash":
                    self.assertEqual(event[0]["o"], anchor / 2)
                    self.assertEqual(event[0]["c"], anchor / 2)
                    self.assertEqual(event[0]["v"], before["v"] / 100)
                elif scenario == "bear":
                    self.assertEqual(len(event), 120)
                    self.assertEqual(event[-1]["c"], anchor / 5)
                    self.assertTrue(all(r["c"] < r["o"] for r in event))
                elif scenario == "spread":
                    self.assertEqual([r["spread_bps"] for r in event], [10*before["spread_bps"]]*10)
                elif scenario == "flash":
                    self.assertAlmostEqual(event[0]["l"] / anchor, .7)
                    self.assertEqual(event[0]["o"], event[0]["c"])
                elif scenario == "chop":
                    self.assertEqual(len(event), 30)
                    for i, row in enumerate(event):
                        self.assertAlmostEqual(row["c"] / anchor, .9 if i % 2 else 1.1)
                elif scenario == "outage":
                    self.assertEqual(event, [])
                    self.assertFalse(any(r["stale"] for r in rows))
                else:
                    self.assertEqual(len(event), 6)
                    for row in event:
                        self.assertTrue(row["stale"])
                        self.assertEqual(row["observed_at"], before["t"])
                        self.assertEqual(row["v"], before["v"])
                        self.assertEqual({row[k] for k in "ohlc"}, {anchor})
                    self.assertFalse(rows[-1]["stale"])

    def test_cli_lake_json_and_csv(self):
        for scenario in SCENARIOS:
            raw = self.run_cli(scenario)
            self.assertEqual(raw, self.run_cli(scenario))
            rows = json.loads(raw)
            self.check_rows(rows, scenario, "BTC/USD")
            data = self.run_cli(scenario, ".csv")
            self.assertEqual(data, self.run_cli(scenario, ".csv"))
            records = list(csv.DictReader(data.decode().splitlines()))
            self.assertEqual(records, [{k: str(v) for k, v in row.items()} for row in rows])
        self.assertNotEqual(raw, self.run_cli(scenario, seed=912))

    def test_shadowfleet_daily_contract(self):
        # Mirror Bar.valid and the plain decimal grammar from the actual consumer.
        source = Path("internal/shadowfleet/config.go").read_text(encoding="utf-8")
        decimal = re.search(r'var decimal = regexp.MustCompile\("([^"]+)"\)', source)[1]
        for scenario in ("crash", "bear", "spread", "flash", "chop"):
            rows = json.loads(self.run_cli(scenario, schema="shadowfleet"))
            for row in rows:
                self.assertTrue(row["t"].endswith("T00:00:00Z"))
                for k in "ohlcv":
                    self.assertRegex(row[k], decimal)
                    row[k] = float(row[k])
            self.assertEqual(rows, generate(scenario))
        previous = self.run_cli("flash")
        for scenario in ("outage", "stale"):
            self.assertEqual(self.run_cli(scenario, schema="shadowfleet", code=2), previous)
        prior_csv = self.run_cli("bear", ".csv")
        self.assertEqual(self.run_cli("crash", ".csv", "shadowfleet", code=2), prior_csv)
