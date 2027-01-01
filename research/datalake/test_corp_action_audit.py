"""End-to-end audit checks using fabricated files only."""
from fractions import Fraction
import hashlib
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

SCRIPT = Path(__file__).resolve().with_name("corp_action_audit.py")
DAY = "2025-09-10"


def bar(day, price="100", **changes):
    row = dict(timestamp=day + "T14:30:00Z", open=price, high=price, low=price,
               close=price, volume="30")
    return {**row, **changes}


def action(**changes):
    return dict(effective_date=DAY, new=2, old=1, verified=True) | changes


class Audit(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.root = Path(directory.name)
        self.bars = self.root / "bars.json"
        self.actions = self.root / "actions.json"
        self.first = bar("2025-09-09")
        self.split = bar(DAY, "50", prior_shares="2.25")

    def write(self, *rows):
        self.bars.write_text(json.dumps(dict(synthetic=True, symbol="AAA", bars=rows)))

    def pin(self, *actions, symbol="AAA"):
        raw = json.dumps(dict(synthetic=True, symbol=symbol, actions=actions)).encode()
        self.actions.write_bytes(raw)
        return ["--actions", self.actions, "--actions-sha256", hashlib.sha256(raw).hexdigest()]

    def cli(self, code, *args, path=None, cwd=None):
        proc = subprocess.run([sys.executable, "-IS", SCRIPT, path or self.bars, *args],
                              cwd=cwd or self.root, env={}, capture_output=True, timeout=10,
                              stdin=subprocess.DEVNULL)
        self.assertEqual(proc.returncode, code, (proc.stdout, proc.stderr))
        self.assertEqual(proc.stderr, b"")
        report = json.loads(proc.stdout)
        self.assertEqual(proc.stdout, json.dumps(report, sort_keys=True, separators=(",", ":")).encode() + b"\n")
        self.assertIs(report["tier3_locked"], True)
        self.assertIs(report["synthetic"], True)
        if code == 2:
            self.assertEqual(report["status"], "refused")
            self.assertNotIn("findings", report)
            self.assertNotIn(str(self.root), proc.stdout.decode())
        return report

    def test_clean_repeatable_and_read_only(self):
        self.write(self.first, bar(DAY, "101", timestamp=DAY + "T23:59:59.999999999Z"))
        original = self.bars.read_bytes(), self.bars.stat().st_ctime_ns
        report = self.cli(0)
        self.assertEqual((report["status"], report["findings"], report["bars"]), ("clean", [], 2))
        self.assertEqual(self.cli(0, path="bars.json"), report)
        self.assertEqual((self.bars.read_bytes(), self.bars.stat().st_ctime_ns), original)
        self.assertEqual(list(self.root.iterdir()), [self.bars])

    def test_missing_action_and_verified_conservation(self):
        self.write(self.first, self.split)
        original = self.bars.read_bytes()
        missing = self.cli(1)
        self.assertEqual(missing["status"], "unreconciled")
        gap, = missing["findings"]
        self.assertEqual((gap["kind"], gap["candidate_new_per_old"], gap["status"]),
                         ("split", "2", "unreconciled"))
        self.assertEqual((gap["prior_value_usd"], gap["raw_open_usd"], gap["raw_change_usd"]),
                         ("225", "112.5", "-112.5"))
        self.assertEqual(-Fraction(gap["raw_change_usd"]) / 500, Fraction("0.225"))
        self.assertNotIn("new_shares", gap)
        for events in ([], [action(verified=False)], [action(effective_date="2025-09-09")],
                       [action(new=3)], [action(new=1, old=2)]):
            with self.subTest(events=events):
                self.assertEqual(self.cli(1, *self.pin(*events)), missing)
        args = self.pin(action())
        before = self.actions.read_bytes(), self.actions.stat().st_ctime_ns
        verified, = self.cli(1, *args)["findings"]
        self.assertEqual(verified, gap | dict(status="reconciled", verified_new_per_old="2",
                                             new_shares="4.5", reconciled_open_usd="225"))
        self.assertEqual((self.actions.read_bytes(), self.actions.stat().st_ctime_ns), before)
        self.assertEqual(self.bars.read_bytes(), original)

    def test_verified_split_preserves_real_move_and_next_comparison(self):
        self.write(bar("2025-09-08"), bar("2025-09-09", "49", prior_shares="2.25"), bar(DAY, "49"))
        gap, = self.cli(1, *self.pin(action(effective_date="2025-09-09")))["findings"]
        self.assertEqual((gap["index"], gap["prior_value_usd"], gap["raw_open_usd"],
                          gap["new_shares"], gap["reconciled_open_usd"]),
                         (1, "225", "110.25", "4.5", "220.5"))

    def test_reverse_and_band_edges_independent_of_jump(self):
        self.write(self.first, bar(DAY, "400", prior_shares="1"))
        gap, = self.cli(1, "--jump", "5")["findings"]
        self.assertEqual((gap["kind"], gap["candidate_new_per_old"], gap["status"]),
                         ("reverse_split", "1/4", "unreconciled"))
        gap, = self.cli(1, *self.pin(action(new=1, old=4)))["findings"]
        self.assertEqual((gap["new_shares"], gap["reconciled_open_usd"]), ("0.25", "100"))
        self.write(self.first, bar(DAY, "51.5"))
        self.assertEqual(self.cli(1, "--jump", "1")["findings"][0]["kind"], "split")
        self.write(self.first, bar(DAY, "51.500000000000000001"))
        self.cli(0, "--jump", "1")

    def test_jump_uses_open_and_previous_close(self):
        self.write(bar("2025-09-09", "108", close="100", low="100"),
                   bar(DAY, "110", close="100", low="100"))
        self.cli(0)
        gap, = self.cli(1, "--jump", "0.1")["findings"]
        self.assertEqual((gap["kind"], gap["open_over_prior_close"], gap["status"]),
                         ("price_jump", "11/10", "unreconciled"))
        for value in ("0", "-1", "NaN"):
            self.cli(2, "--jump", value)

    def test_bad_prices_and_volume(self):
        for changes, kind in [
                ({"low": "0"}, "nonpositive_ohlc"), ({"close": "-1"}, "nonpositive_ohlc"),
                ({"open": "101"}, "invalid_high"), ({"close": "101"}, "invalid_high"),
                ({"open": "99"}, "invalid_low"), ({"close": "99"}, "invalid_low"),
                ({"volume": "0"}, "zero_volume"), ({"volume": "-1"}, "negative_volume")]:
            with self.subTest(changes=changes):
                self.write(bar(DAY, **changes))
                self.assertIn(kind, [f["kind"] for f in self.cli(1)["findings"]])

    def test_input_order_and_equivalent_instants(self):
        self.write(bar("2025-09-08"), self.first, bar("2025-09-08", timestamp="2025-09-08T15:00:00Z"))
        self.assertEqual([(f["index"], f["kind"]) for f in self.cli(1)["findings"]],
                         [(2, "duplicate_session"), (2, "unsorted_timestamp")])
        self.write(self.first, bar(DAY), bar("2025-09-09", timestamp="2025-09-09T14:30:00.000Z"))
        self.assertEqual([(f["index"], f["kind"]) for f in self.cli(1)["findings"]],
                         [(2, "duplicate_timestamp"), (2, "unsorted_timestamp")])
        self.write(self.first, self.split, self.split)
        found = self.cli(1, *self.pin(action()))["findings"]
        self.assertEqual([f["kind"] for f in found], ["split", "duplicate_timestamp"])
        self.assertEqual(found[0]["status"], "unreconciled")
        self.write(bar(DAY), bar(DAY, timestamp=DAY + "T14:30:00.000000001Z"))
        self.assertEqual(self.cli(1)["findings"][0]["kind"], "duplicate_session")

    def test_refuse_whole_file_before_scoring(self):
        for stamp in ("2025-09-11T00:00:00Z", "2025-09-12T00:00:00Z"):
            self.write(self.first, self.split, dict(timestamp=stamp))
            self.assertEqual(self.cli(2)["reason"], "cutoff")
        for stamp in ("2025-09-10T24:00:00Z", "2025-09-10T23:01:00-01:00", "2025-02-29T00:00:00Z"):
            self.write(bar(DAY, timestamp=stamp))
            self.cli(2)
        self.write(self.first, self.split)
        self.assertEqual(self.cli(2, *self.pin(action(effective_date="2025-09-11")))["reason"], "cutoff")

    def test_invalid_evidence(self):
        self.write(self.first, self.split)
        args = self.pin(action())
        self.actions.write_bytes(self.actions.read_bytes() + b"\n")
        self.assertEqual(self.cli(2, *args)["reason"], "action_pin_mismatch")
        self.cli(2, *args[:2])
        self.cli(2, *args[2:])
        self.cli(2, *self.pin(action(), action()))
        self.cli(2, *self.pin(action(), symbol="BBB"))
        for invalid in (action(new=True), action(old=0), action(verified=1)):
            self.cli(2, *self.pin(invalid))

    def test_strict_input(self):
        self.write()
        self.cli(2)
        for value in ("NaN", "Infinity", True, "1e500", 1.1):
            self.write(bar(DAY, open=value))
            self.cli(2)
        self.write(self.first)
        raw = self.bars.read_text()
        for mutation in (raw.replace("true", "false"), raw.replace("{", '{"symbol":"AAA",', 1),
                         raw + "{}", "[]"):
            self.bars.write_text(mutation)
            self.cli(2)

    def test_holdout_names_and_aliases(self):
        self.write(self.first)
        blocked = self.root / "prefix-SeAlEd-HoLdOuT-synthetic"
        self.assertEqual(self.cli(2, path=blocked)["reason"], "unsafe_path")
        self.assertEqual(self.cli(2, "--actions", blocked, "--actions-sha256", "0" * 64)["reason"],
                         "unsafe_path")
        blocked.mkdir()
        self.assertEqual(self.cli(2, path=blocked / "file")["reason"], "unsafe_path")
        self.assertEqual(self.cli(2, path="file", cwd=blocked)["reason"], "unsafe_path")
        alias = self.root / "alias"
        alias.symlink_to(self.bars)
        self.cli(2, path=alias)
        folder = self.root / "folder"
        folder.symlink_to(self.root, target_is_directory=True)
        self.cli(2, path=folder / "bars.json")
        self.cli(2, path=self.root / ".." / self.root.name / "bars.json")
        os.link(self.bars, self.root / "link")
        self.cli(2)


if __name__ == "__main__":
    unittest.main()
