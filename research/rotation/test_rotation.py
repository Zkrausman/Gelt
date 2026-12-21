"""Synthetic closed daily panels, independent of providers and Go tooling."""
import json
import math
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

from research.datalake import lake
from research import rotation as r
from research.stats.pbo import pbo
from research.stats.spa import spa

A, B, *REST = r.SYMBOLS


def panel(days=32):
    start = lake.parse("2020-01-01T00:00:00Z")
    return {s: [dict(t=lake.stamp(start+i*lake.STEPS["1Day"]), o=100, c=100)
                for i in range(r.PREFIX+days)] for s in r.SYMBOLS}


def raw(data, **kwargs):
    return r.replay(data, k=1, **kwargs)["runs"]["1x"]["books"]["raw"]


class Rotation(unittest.TestCase):
    def test_missing_open_and_no_same_day_rerank(self):
        data = panel(1)
        data[A][-2]["c"] = 125
        data[B][-2]["c"] = 110
        data[B][-1]["c"] = 9999
        del data[A][-1]["o"]
        book = raw(data)
        decision, = book["decisions"]
        self.assertEqual(decision["target"], [A])
        self.assertEqual(decision["missing_open"], [A])
        self.assertEqual(decision["status"], "MISSING_OPEN")
        self.assertEqual(book["trades"], 0)
        self.assertEqual(book["returns"], [0])
        data[A][-1]["o"] = 130
        filled = raw(data)["decisions"]
        self.assertEqual(filled[0]["fills"], [[A, "buy", 130]])
        data[B][-1]["c"] = 1
        self.assertEqual(raw(data)["decisions"], filled)

    def test_buffer_and_cadence(self):
        data = panel()
        data[A][151]["c"] = 120
        data[B][151]["c"] = 110
        data[A][158]["c"] = 111
        data[B][158]["c"] = 112
        buffered, plain = raw(data), raw(data, buffer=0)
        self.assertEqual(buffered["decisions"][1]["fills"], [])
        self.assertEqual(plain["decisions"][1]["fills"], [[A, "sell", 100], [B, "buy", 100]])
        self.assertEqual(buffered["trades"], 2)
        self.assertEqual(plain["trades"], 4)
        self.assertGreater(buffered["net_return"], plain["net_return"])
        for cadence, step in (("weekly", 7), ("biweekly", 14), ("monthly", 30)):
            self.assertEqual([d["t"] for d in raw(data, cadence=cadence)["decisions"]],
                             [row["t"] for row in data[A][152::step]])

    def test_exit_blocked_then_cash(self):
        data = panel(15)
        data[A][151]["c"] = 120
        data[A][159].update(o=None, c=110)
        book = raw(data)
        self.assertEqual([d["status"] for d in book["decisions"]],
                         ["INVESTED", "MISSING_OPEN", "FILTER_CASH"])
        self.assertAlmostEqual(book["returns"][7], .1)
        self.assertEqual(book["decisions"][2]["fills"], [[A, "sell", 100]])
        flat = raw(panel(180))
        self.assertEqual(flat["returns"], [0]*180)
        self.assertEqual(flat["fees_usd"], 0)
        self.assertTrue(all(d["status"] == "FILTER_CASH" for d in flat["decisions"]))

    def test_round_trip_costs_and_partial_cash(self):
        data = panel(8)
        data[A][151]["c"] = 125
        report = r.replay(data, k=2)
        for m in (1, 2, 3):
            book = report["runs"][f"{m}x"]["books"]["raw"]
            slip = .0005*m
            expected = .5*((1-.0025)**2*(1-slip)/(1+slip)-1)
            self.assertAlmostEqual(book["net_return"], expected)
            self.assertAlmostEqual(book["fees_usd"]+book["slippage_usd"], -10000*expected)
            self.assertAlmostEqual(book["fees_usd"], .0025*book["gross_traded_usd"])
            self.assertEqual(book["trades"], 2)

    def test_exact_sma_tie_and_delayed_control(self):
        prices = {s: [1000.08]*153 for s in r.SYMBOLS}
        self.assertEqual(r._ab(prices, 152), [None, None])
        data = panel(3)
        data[A][152]["o"] = None
        for cadence in r.CADENCE:
            control = r.replay(data, cadence=cadence)["runs"]["1x"]["books"]["equal_weight"]
            self.assertEqual(control["trades"], 6)
            self.assertEqual([d["status"] for d in control["decisions"]],
                             ["MISSING_OPEN", "INVESTED"])
            self.assertEqual(control["decisions"][1]["t"], data[A][153]["t"])

    def test_control_definitions(self):
        data = panel(2)
        for s in (A, B):
            data[s][150]["c"] = 101
        books = r.replay(data)["runs"]["1x"]["books"]
        equal, ab = books["equal_weight"], books["ab"]
        self.assertEqual(equal["trades"], 6)
        self.assertEqual(ab["decisions"][0]["target"], [A, B])
        self.assertEqual(ab["decisions"][1]["target"], [A, None])
        self.assertEqual(ab["trades"], 3)
        self.assertAlmostEqual(ab["returns"][0], equal["returns"][0])

    def test_family_alignment_and_guards(self):
        data = panel(168)
        for j, s in enumerate(r.SYMBOLS):
            for i, row in enumerate(data[s]):
                row["c"] = 100 + 8*math.sin(.23*i+j) + j*math.cos(.5*i)
        with patch.object(r, "pbo", wraps=pbo) as check, patch.object(r, "spa", wraps=spa) as family:
            report = r.replay(data, k=1, buffer=0)
        self.assertEqual(check.call_count, 3)
        self.assertEqual(family.call_count, 6)
        self.assertEqual(report["dates"], [row["t"] for row in data[A][152:]])
        for i, run in enumerate(report["runs"].values()):
            books = run["books"]
            matrix = list(zip(*(books[s]["returns"] for s in r.CANDIDATES)))
            self.assertEqual(len(matrix), 168)
            self.assertEqual(len(matrix[0]), 3)
            self.assertEqual(check.call_args_list[i].args, (matrix,))
            counts = [books[s]["trades"] for s in r.CANDIDATES]
            for j, name in enumerate(r.CONTROLS):
                call = family.call_args_list[2*i+j]
                self.assertEqual(call.args, (matrix, books[name]["returns"]))
                self.assertEqual(call.kwargs["n_trades"], counts)
                self.assertIn("reality_check", run["family_vs"][name])
        short = r.replay(panel(160))["runs"]["1x"]
        self.assertEqual(short["family_vs"], {s: "INSUFFICIENT_SAMPLES" for s in r.CONTROLS})
        self.assertEqual(short["pbo"], "ZERO_VARIANCE")

    def test_cli_and_alignment(self):
        with tempfile.TemporaryDirectory() as work:
            src, out = Path(work)/"input.json", Path(work)/"result.json"
            data = panel()
            src.write_bytes(lake.encode(data))
            cmd = [sys.executable, "-B", "-m", "research.rotation", "--input", src, "--out", out]
            subprocess.run(cmd, timeout=10, check=True)
            first = out.read_bytes()
            subprocess.run(cmd, timeout=10, check=True)
            self.assertEqual(first, out.read_bytes())
            self.assertEqual(json.loads(first)["schema"], "gelt.rotation.replay.v1")
            data[A].pop()
            src.write_bytes(lake.encode(data))
            self.assertEqual(subprocess.run(cmd, capture_output=True, timeout=10).returncode, 2)
            self.assertEqual(first, out.read_bytes())
        for patch_row in ({"c": 0}, {"o": True}, {"stale": True}, {"t": "2020-01-01T00:00:00+00:00"}):
            data = panel()
            data[A][0].update(patch_row)
            with self.assertRaises(ValueError):
                r.replay(data)
