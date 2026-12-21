"""Offline crossing, transfer and eligibility regressions."""
import copy
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parent))
import paper_daily as p


class Transfers(unittest.TestCase):
    def test_trace(self):
        lines = (p.HERE / "paper-daily.jsonl").read_bytes().splitlines(keepends=True)
        for (source, env), line in zip(p.sources(), lines, strict=True):
            row = p.trace(source, env)
            self.assertEqual(row["claim_check_result"]["result"], "UNVERIFIABLE")
            self.assertEqual(p.trace_line(row), line)
            for field, value in (("rank", 1), ("qualification", "PASS"), ("cost_usd", False)):
                with self.assertRaises(ValueError):
                    p.trace_line(dict(row, **{field: value}))
            altered = copy.deepcopy(row)
            altered["final_output_or_not_representable"]["packet"]["fast"] += 1
            with self.assertRaises(ValueError):
                p.trace_line(altered)

    def test_daily(self):
        with tempfile.TemporaryDirectory() as tmp:
            binary = Path(tmp) / "daily"
            subprocess.run(["go", "build", "-mod=readonly", "-buildvcs=false", "-o", binary,
                            "./research/intake/daily"], check=True,
                           env=dict(os.environ, GOTOOLCHAIN="local", GOPROXY="off", GOWORK="off",
                                    GOTELEMETRY="off", GOFLAGS="-p=2", GOMAXPROCS="2"))
            for _, env in p.sources():
                packet = env["packet"]
                bars = [dict(Day=p.b.stamp(p.b.FIRST+i*p.b.DAY), Open="100.01",
                             Close="100" if i < 151 else "101") for i in range(160)]
                steps = list(p.signals(packet, bars))
                self.assertFalse(steps[0]["Long"])
                self.assertTrue(steps[1]["Enter"])
                for slip in (5, 10):
                    path = p.replay(binary, packet, bars, slip)
                    self.assertEqual(path[0], (0, 0))
                    self.assertEqual(path[1][1], 1)
                    self.assertGreater(path[-1][1], 0)
                if packet["kind"] == "sma":
                    bars[151]["Close"] = "100.00000000000000001"
                    self.assertTrue(list(p.signals(packet, bars))[1]["Enter"])
                    p.replay(binary, packet, bars, 5)
                with self.assertRaises(subprocess.CalledProcessError):
                    p.replay(binary, dict(packet, symbol="ETH/USD"), bars, 5)

    def test_board(self):
        rows = []
        for symbol in p.b.SYMBOLS:
            names = list(p.CONTROLS)
            if symbol == "BTC/USD":
                names.extend("arXiv:"+key for key in p.PINS)
            for bp in (5, 10):
                for a, z in [*p.FOLDS, (p.FOLDS[0][0], p.b.LAST)]:
                    flat = [("chop", p.F(0), p.F(0))] * ((z-a).days+1)
                    rows.extend(p.summarize(symbol, bp, a, z, dict.fromkeys(names, flat)))
        board = dict(schema="daily-transfer/v1", dataset_sha256=p.b.PIN, rows=rows)
        p.validate(board)
        for field, value in (("rank", 1), ("qualification", "PASS"), ("symbol", "ETH/USD"),
                             ("net_return", "NaN"), ("regimes", [])):
            with self.assertRaises(ValueError):
                p.validate(dict(board, rows=[dict(rows[0], **{field: value}), *rows[1:]]))
        with self.assertRaises(ValueError):
            p.validate(dict(board, rows=rows[:-1]))


if __name__ == "__main__":
    unittest.main()
