"""Boundary checks on synthetic stress rows and their lake interface."""
from decimal import Decimal
from pathlib import Path
import socket
import tempfile
import unittest
from unittest.mock import patch

from research import stress
from research.datalake import lake


def setUpModule():
    # Also enforce offline operation when run outside the isolated test runner.
    for name in ("socket", "create_connection", "getaddrinfo"):
        guard = patch.object(socket, name, side_effect=AssertionError("offline tests only"))
        guard.start()
        unittest.addModuleCleanup(guard.stop)


class StressEdges(unittest.TestCase):
    def test_empty_and_one_bar_windows(self):
        # Generation has a fixed horizon. Inspect slices over one expected slot.
        for scenario, frame in (("flash", "1Day"), ("outage", "1Hour")):
            rows = stress.generate(scenario)
            end = stress.START + lake.STEPS[frame]
            with self.subTest(frame=frame):
                self.assertEqual(lake.inspect(rows[:0], frame, stress.START, end, end),
                                 dict(status="GAP", errors=[],
                                      gaps=[[lake.stamp(stress.START), lake.stamp(end)]]))
                self.assertEqual(lake.inspect(rows[:1], frame, stress.START, end, end),
                                 dict(status="PASS", errors=[], gaps=[]))

    def test_flash_low_and_recovery(self):
        for symbol in stress.SYMBOLS:
            for seed in (0, 612, -5):
                with self.subTest(symbol=symbol, seed=seed):
                    rows = stress.generate("flash", symbol=symbol, seed=seed)
                    event, = [row for row in rows if row["phase"] == "event"]
                    self.assertEqual(event["o"], rows[179]["c"])
                    self.assertGreater(event["l"], 0)
                    self.assertEqual(Decimal(str(event["l"])) * 10, Decimal(str(event["o"])) * 7)
                    self.assertEqual(event["c"], event["o"])

    def test_outage_exactly_six_missing_hours(self):
        for symbol in stress.SYMBOLS:
            rows = stress.generate("outage", symbol=symbol, seed=612)
            end = stress.START + 40 * lake.STEPS["1Hour"]
            report = lake.inspect(rows, "1Hour", stress.START, end, end)
            self.assertEqual(report, dict(status="GAP", errors=[],
                                          gaps=[["2020-01-02T00:00:00Z", "2020-01-02T06:00:00Z"]]))
            self.assertEqual(len(rows), 34)
            self.assertEqual([r["phase"] for r in rows], ["before"] * 24 + ["after"] * 10)

    def test_seeded_export_bytes(self):
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / "tape.json"
            for scenario in ("flash", "outage"):
                with self.subTest(scenario=scenario):
                    stress.export(path, scenario, seed=612)
                    first = path.read_bytes()
                    stress.export(path, scenario, seed=613)
                    self.assertNotEqual(first, path.read_bytes())
                    stress.export(path, scenario, seed=612)
                    self.assertEqual(first, path.read_bytes())
