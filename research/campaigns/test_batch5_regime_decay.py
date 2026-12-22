"""Offline procedure evidence only."""
import hashlib
import json
from pathlib import Path
import subprocess
import sys
import unittest
from unittest.mock import patch

from research.campaigns import batch5_regime_decay as campaign


ROOT = Path(__file__).resolve().parents[2]
MODULE = "research.campaigns.batch5_regime_decay"
SHA256 = "5a0b748dd0df5f188eed33794fba0674dfdc7261974ed1d8c98fa7904035136c"


class RegimeDecay(unittest.TestCase):
    def test_entry_point_digest_without_site_or_network(self):
        # Install the guard before importing any campaign modules.
        guarded = """
import sys
def guard(event, args):
    if event.startswith("socket.") or event in ("subprocess.Popen", "os.system"):
        raise AssertionError(event)
sys.addaudithook(guard)
import runpy
sys.path.insert(0, sys.argv[1])
runpy.run_module(sys.argv[2], run_name="__main__")
"""
        outputs = []
        for args in (["-S", "-m", MODULE], ["-IS", "-c", guarded, str(ROOT), MODULE]):
            run = subprocess.run([sys.executable, "-B", *args], cwd=ROOT, timeout=30,
                                 capture_output=True, check=True)
            self.assertEqual(run.stderr, b"")
            outputs.append(run.stdout)
        self.assertEqual(*outputs)
        self.assertEqual(hashlib.sha256(outputs[0]).hexdigest(), SHA256)
        card = json.loads(outputs[0])
        self.assertEqual(card["evidence"], "SYNTHETIC_ONLY")
        self.assertEqual(card["qualification"], "NOT_PROVED")
        self.assertEqual(card["objective_findings"], [])
        self.assertEqual(card["extraction_fixture"]["cases"], 13)
        self.assertEqual(card["extraction_fixture"]["failed_sources"], [])

    def test_shift_and_control(self):
        cases = {name: (history, forward) for name, history, forward in campaign.fixtures()}
        history, control = cases["control"]
        baseline, fade = cases["fade"]
        self.assertEqual(history, baseline)
        self.assertEqual(len(control), len(fade))
        for i, (a, b) in enumerate(zip(control, fade), 1):
            self.assertEqual(a["bar_ts"], b["bar_ts"])
            self.assertAlmostEqual(a["return"] - b["return"], i * .0002)
        steady = campaign.score("control", history, control)
        shifted = campaign.score("fade", baseline, fade)
        self.assertEqual(steady["verdict"], "HEALTHY")
        self.assertEqual(shifted["verdict"], "DECAY_ALERT")
        self.assertAlmostEqual(steady["expectancy_change_bps"] - shifted["expectancy_change_bps"], 21)
        first = shifted["first_observed"]
        self.assertLess(first["WATCH"], first["DECAY_ALERT"])
        prefix = [row for row in fade if row["bar_ts"] <= first["DECAY_ALERT"]]
        self.assertLess(len(prefix), len(fade))
        self.assertEqual(campaign.score("fade", baseline, prefix)["first_observed"], first)
        for regime in ("bear", "chop"):
            self.assertEqual(campaign.score(regime, *cases[regime])["verdict"], "STRUCTURAL_BREAK")
        spread = campaign.score("spread", *cases["spread"])
        self.assertEqual(spread["triggers"], ["SLIPPAGE_DRIFT"])
        self.assertEqual(spread["slippage_change_bps"], 45)

    def test_insufficient_or_flat_withholds_verdict(self):
        with patch.object(campaign.stress, "generate", return_value=[]):
            rows = campaign.scorecard()["regimes"]
        self.assertEqual(len(rows), 5)
        for row in rows:
            self.assertIsNone(row["verdict"])
            self.assertEqual(row["limitation"], "INSUFFICIENT_SAMPLES")
        name, history, forward = next(campaign.fixtures())
        for back, future in ((history[:-1], forward), (history, forward[:4])):
            self.assertEqual(campaign.score(name, back, future)["limitation"], "INSUFFICIENT_SAMPLES")
        flat = [{**row, "return": 0} for row in history]
        self.assertEqual(campaign.score(name, flat, forward)["limitation"], "ZERO_VARIANCE")

    def test_provenance_and_time(self):
        bar = campaign.stress.generate("bear")[0]
        for fields in ({"stale": True}, {"provenance": "unknown"}, {"timeframe": "1Hour"}):
            with self.assertRaises(ValueError):
                campaign.daily([dict(bar, **fields)])
        name, history, forward = next(campaign.fixtures())
        with self.assertRaisesRegex(ValueError, "noncontiguous"):
            campaign.score(name, history, forward[:5] + forward[6:])
        for invalid in (history[-10:], forward[1:]):
            with self.assertRaisesRegex(ValueError, "noncontiguous"):
                campaign.score(name, history, invalid)


if __name__ == "__main__":
    unittest.main()
