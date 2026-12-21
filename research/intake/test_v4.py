import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parent))
import v4_corpus as c
from v4_gate import hurdle, inference, qualify
from v4_math import F, decisions, path


class Parity(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        tmp = tempfile.TemporaryDirectory()
        cls.addClassCleanup(tmp.cleanup)
        cls.binary = Path(tmp.name)/"bridge"
        subprocess.run(["go", "build", "-mod=readonly", "-buildvcs=false",
                        "-o", cls.binary, "./research/intake/v4"], check=True,
                       env=dict(os.environ, GOPROXY="off", GOWORK="off",
                                GOFLAGS="-p=2", GOMAXPROCS="2"))

    def bars(self, values):
        return c.tape({c.b.FIRST+i*c.b.DAY: dict.fromkeys("ohlc", str(x))
                       for i, x in enumerate(values)}, "BTC/USD")

    def test_wilder_stop_reset_and_gap(self):
        bars = self.bars(list(range(100, 85, -1))+[89, 94, 96, 98, 100])
        p = c.packet(("rsi14", 30, 55), stop=3500)
        bars[16]["Low"] = "61.1"
        steps = list(decisions(self.binary, p, bars, 16, 0))
        self.assertEqual(steps[0], (1, 0, F("61.1")))
        self.assertEqual(steps[1][0], 1)
        bars[17].update(Open="40", Low="35")
        bars[16]["Low"] = "94"
        steps = list(decisions(self.binary, p, bars, 16, 0))
        self.assertEqual(steps[1][2], 35)
        self.assertEqual(steps[2][0], 0)
        self.assertLess(list(path(bars[16:], steps, 0))[1][0], F(-1, 2))

    def test_log_mean_blend_and_causality(self):
        bars = self.bars([1, 9, 4, 1, 1, 1])
        p = c.packet(("log_ma_spread", 3, 0), ("sma", 1, 3))
        # 4 > geometric mean, 4 < arithmetic mean.
        first = list(decisions(self.binary, p, bars, 4, 5))[0]
        self.assertEqual(first[0], F(1, 2))
        self.assertEqual(first, list(decisions(self.binary, p, self.bars([1, 9, 4, 99, 99]), 4, 5))[0])
        self.assertEqual(list(decisions(self.binary, p, self.bars([4]*5), 4, 5))[0][0], 0)
        blend = c.candidates()[24]["Blend 8"]
        self.assertEqual(list(decisions(self.binary, blend, self.bars(range(1, 256)), 254, 5))[0][0], 1)

    def test_dated_carry(self):
        bars = self.bars([2, 1, 3, 4, 5])
        p = dict(c.packet(("momentum", 1, 0)), cash="dated")
        rates = [dict(Day=x["Day"], Known=x["Day"], Return="0.000123") for x in bars[3:]]
        steps = list(decisions(self.binary, p, bars, 3, 5, rates))
        self.assertEqual(steps, [(0, F("0.000123"), None), (1, 0, None)])
        self.assertEqual(list(path(bars[3:], steps, 5))[0][0], F("0.000123"))
        for bad in [[], rates[::-1], [dict(rates[0], Known=rates[1]["Day"]), rates[1]]]:
            with self.assertRaises(subprocess.CalledProcessError):
                list(decisions(self.binary, p, bars, 3, 5, bad))


class Screen(unittest.TestCase):
    def test_penalty(self):
        xs = [.01, -.009]*100
        single = inference(xs, 0, 1)
        multiple = inference(xs, hurdle([.01]*19, len(xs)), 19)
        self.assertLess(multiple[0], single[0])
        self.assertGreater(multiple[1], single[1])
        self.assertEqual(inference([0]*20, 0, 1), (None, None))

    def test_gate(self):
        rs = [F(1, 50), F(-1, 100), F(1, 80)]*100
        paths = {bp: [(r, F(1)) for r in rs] for bp in c.COSTS}
        paths[15] = [(-r, t) for r, t in paths[15]]
        result = qualify(paths, ["bull", "chop", "bear"]*100, {"50/50": list(map(float, rs))},
                         0, 1, None, [dict(Test=0, End=len(rs))])
        self.assertIn("ANNUAL_TURNOVER_GT_24", result["reasons"])
        self.assertIn("NONPOSITIVE_NET_15BP", result["reasons"])
        self.assertEqual(result["regimes"]["bear"]["days"], 100)

    def test_corpus(self):
        root = c.HERE.parents[1]/"docs/research"
        data = json.loads((root/(c.REPORT+".json")).read_bytes())
        self.assertEqual(c.markdown(data), (root/(c.REPORT+".md")).read_text())
        self.assertEqual(c.ledger(c.candidates()), data["papers"])
        self.assertEqual(len(data["papers"]), 26)
        self.assertEqual(len(data["results"]), data["N_trials"])
        self.assertEqual(data["N_trials"], 19)
        for arms in c.candidates().values():
            for k, p in arms.items():
                self.assertEqual(data["results"][k]["packet"], p)
        spike = data["results"]["SMA7/21"]
        self.assertEqual(spike["verdict"], "REJECT")
        self.assertIn("FRAGILE_SPIKE_FLEET_527", spike["reasons"])
        self.assertLess(spike["dsr"], .95)


if __name__ == "__main__":
    unittest.main()
