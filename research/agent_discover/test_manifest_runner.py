"""Synthetic, local executable contract. No Go compiler or market data required."""
from fractions import Fraction
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

from research.agent_discover import digest_pipeline, manifest_bridge, manifest_runner as runner
from research.agent_discover.test_intake_cards import card, synthetic_ledger
from research.agent_discover.test_manifest_bridge import request
from research.factory.ledger import decode, digest, encode


STUB = r"""
from hashlib import sha256
import json
import os
from pathlib import Path
import sys

root = Path(__file__).parent
assert len(sys.argv) == 7
assert sys.argv[1::2] == ["-barbell-manifest", "-etf-tape", "-crypto-tape"]
assert "RUNNER_CANARY" not in os.environ
manifest, etf, crypto = map(Path, sys.argv[2::2])
with (root / "calls").open("a") as log:
    print(manifest.name, file=log)
config = json.loads((root / "config").read_bytes())[manifest.name]
source = json.loads(crypto.read_bytes())["source"]
config.update(config.get("venues", {}).get(source, {}))
if config.get("rebuild"):
    with Path(__file__).open("a") as script:
        script.write("\n# changed build\n")
if config.get("replace"):
    (root / "original" / "z.json").write_text("{}")
    (root / "etf").write_text("{}")
    (root / "crypto").write_text("{}")
if "error" in config:
    print("private child detail", file=sys.stderr)
    print("private stdout")
    sys.exit(config["error"])

doc = json.loads(manifest.read_bytes())
def pin(path):
    return sha256(path.read_bytes()).hexdigest()
code = config.get("code", 0)
runs = [dict(stress=i, final_equity=501, max_dd=0, hard=[], peak=[], dust=0)
        for i in (1, 2, 3)]
runs[1].update(config.get("tier", {}))
for row in runs:
    row.update(config.get("tiers", {}).get(str(row["stress"]), {}))
if config.get("shuffle"):
    runs.reverse()
    runs = runs[1:] + runs[:1]
report = dict(status="FAIL" if code else "EVALUATED", qualification="NOT_QUALIFIED",
              candidate=doc["candidate"], tier3_locked=True, route="ROUTE_SHADOW_ONLY",
              source=source, split="trainval", enforce_breaker=doc["enforce_breaker"],
              cost_profile=("batch23_etf_5_5_crypto_25_25_bp" if doc["allocator"] in ("invvol", "fixed_25bp")
                            else "legacy_etf_5_5_crypto_15_25_bp"),
              manifest_sha256=pin(manifest), etf_tape_sha256=pin(etf), crypto_tape_sha256=pin(crypto),
              gates=dict(all_passed=code == 0), runs=runs)
report.update(config.get("override", {}))
raw = json.dumps(report, sort_keys=True, indent=1) + "\n"
if "number" in config:
    raw = raw.replace('"EXACT"', config["number"])
if "suffix" in config:
    raw += config["suffix"]
if config.get("repeat"):
    raw = '{"tier3_locked":false,' + raw[1:]
sys.stdout.buffer.write(raw.encode())
sys.exit(code)
"""


class Runner(unittest.TestCase):
    def setUp(self):
        self.root = Path(self.enterContext(tempfile.TemporaryDirectory()))
        self.bin = self.root / "qualify stub"
        self.bin.write_text(f"#!{sys.executable}\n" + STUB)
        self.bin.chmod(0o700)
        self.directory = self.root / "original"
        self.directory.mkdir(mode=0o700)
        self.calls = self.root / "calls"
        self.etf, self.crypto = self.root / "etf", self.root / "crypto"
        self.out = self.root / "output"
        self.config = {}
        for path, symbol in ((self.etf, "GLD"), (self.crypto, "BTC/USD")):
            path.write_bytes(encode(dict(source="synthetic", tier3_locked=True,
                                         route="ROUTE_SHADOW_ONLY", sessions=[1757376000, 1757462400],
                                         bars={symbol: [["100", "100"], ["101", "101"]]})))

    def add(self, name, *, change=None, **config):
        doc = manifest_bridge.build_manifest(request(candidate=name[:-5]))
        doc.update(change or {})
        (self.directory / name).write_bytes(encode(doc))
        self.config[name] = config

    def command(self, *extra, output=None, legacy=True):
        (self.root / "config").write_bytes(encode(self.config))
        return subprocess.run(
            [sys.executable, "-B", "-m", "research.agent_discover.manifest_runner",
             "--gelt-qualify-bin", self.bin, "--manifest-dir", self.directory,
             "--etf-tape", self.etf, *(["--crypto-tape", self.crypto] if legacy else []),
             "--out", output or self.out, *extra],
            cwd=Path(__file__).resolve().parents[2], env={"RUNNER_CANARY": "synthetic"},
            capture_output=True, timeout=15)

    def batch(self, **kwargs):
        (self.root / "config").write_bytes(encode(self.config))
        return runner.run_batch(self.bin, self.directory, self.etf, self.crypto, **kwargs)

    def blocked(self):
        with self.assertRaises((ValueError, OSError)):
            self.batch()
        self.assertFalse(self.calls.exists(), "a child ran before full preflight")
        self.assertFalse(self.out.exists())

    def named_tapes(self):
        self.alpaca = self.root / "alpaca"
        spot = decode(self.crypto.read_bytes())
        for path, source in ((self.crypto, "coinbase"), (self.alpaca, "alpaca")):
            path.write_bytes(encode(dict(spot, source=source)))
        self.etf.write_bytes(encode(dict(decode(self.etf.read_bytes()), source="macro")))
        return ("--coinbase-crypto-tape", self.crypto, "--alpaca-crypto-tape", self.alpaca)

    def test_batch30_pinned_report_profiles(self):
        for index in range(11, 15):
            self.add(f"{index}.json", change=request(index))
        (self.root / "config").write_bytes(encode(self.config))
        batch, funds, spot, venue, pins = runner.preflight(self.directory, self.etf, self.crypto)
        (self.root / "candidates").mkdir()
        (self.root / "etf.json").write_bytes(funds)
        (self.root / "crypto.json").write_bytes(spot)
        self.assertEqual(len(batch), 4)
        for item in batch:
            profile = manifest_bridge.cost_profile(item[2])
            report, tiers, _ = runner.evaluate(self.bin, self.root, item, venue,
                                                dict(pins, cost_profile=profile), 10)
            self.assertEqual(report["cost_profile"], profile)
            self.assertEqual(set(tiers), {1, 2, 3})
        wrong = dict(pins, cost_profile="legacy_etf_5_5_crypto_15_25_bp")
        with self.assertRaises(runner.EvaluatorError):
            runner.evaluate(self.bin, self.root, batch[0], venue, wrong, 10)
        self.add("bad.json", change=request(11, crypto_variant="donchian_55_20"))
        self.calls.unlink()
        self.blocked()

    def test_named_matched_fixed_controls_require_two_sided_25bp(self):
        flags = self.named_tapes()
        for index in (11, 12):
            self.add(f"{index}.json", change=request(index))
        result = self.command(*flags, legacy=False)
        self.assertEqual((result.returncode, result.stderr), (0, b""))
        rows = decode(result.stdout)["rows"]
        self.assertEqual({row["etf_variant"] for row in rows}, {"macro6_120d", "macro6_lowvol_60"})
        for row in rows:
            self.assertEqual(row["allocator"], "fixed_25bp")
            self.assertEqual(set(row["venues"]), {"coinbase", "alpaca"})
            for score in row["venues"].values():
                self.assertEqual(score["cost_profile"], "batch23_etf_5_5_crypto_25_25_bp")
                self.assertEqual(set(score["runs"]), {"1x", "2x", "3x"})
        caption = (self.out / "results" / "leaderboard.md").read_text()
        self.assertIn("25/25 bp for InvVol and fixed_25bp", caption)
        for name in self.config:
            with self.subTest(manifest=name):
                self.config[name] = dict(venues={"alpaca": dict(override=dict(
                    cost_profile="legacy_etf_5_5_crypto_15_25_bp"))})
                target = self.root / "wrong-fees"
                bad = self.command(*flags, legacy=False, output=target)
                self.assertEqual((bad.returncode, bad.stdout), (2, b""))
                self.assertFalse(target.exists())
                self.config[name] = {}

    def test_named_venue_exact_scores_and_fresh_reports(self):
        flags = self.named_tapes()
        self.add("a.json", change=request(6), shuffle=True,
                 tiers={"1": dict(final_equity="EXACT", max_dd="1/12"),
                        "3": dict(final_equity="1450/3", max_dd="1/10")},
                 number="550.000000000000000001", tier=dict(final_equity=550),
                 venues={"alpaca": dict(tier=dict(final_equity=530))})
        self.add("b.json", change=request(5), tier=dict(final_equity=540))
        # High return cannot hide a failed gate. Two same-day breaches count once.
        self.add("c.json", tier=dict(final_equity=600), venues={
            "coinbase": dict(code=1, tiers={"3": dict(hard=["2025-09-09"], peak=["2025-09-09"])})})
        result = self.command(*flags, legacy=False)
        self.assertEqual((result.returncode, result.stderr), (1, b""))
        self.assertEqual(self.calls.read_text().splitlines(), sorted(self.config) * 2)
        board = decode(result.stdout)
        self.assertEqual(board["venue_order"], ["coinbase", "alpaca"])
        self.assertEqual(board["status"], "NOT_QUALIFIED")
        self.assertEqual(board["route"], "ROUTE_SHADOW_ONLY")
        self.assertIs(board["tier3_locked"], True)
        self.assertIs(board["holdout_materialized"], False)
        self.assertEqual(board["evaluator_sha256"], digest(self.bin.read_bytes()))
        for label, path in (("etf", self.etf), ("coinbase", self.crypto), ("alpaca", self.alpaca)):
            self.assertEqual(board["tapes"][label]["sha256"], digest(path.read_bytes()))
        rows = board["rows"]
        self.assertEqual([r["manifest"] for r in rows], ["a.json", "b.json", "c.json"])
        self.assertEqual([r["venues"]["alpaca"]["rank"] for r in rows], [3, 2, 1])
        self.assertEqual([r["venues"]["coinbase"]["rank"] for r in rows], [1, 2, 3])
        runs = rows[0]["venues"]["coinbase"]["runs"]
        self.assertEqual(Fraction(runs["1x"]["net_return_pct"]), 10 + Fraction(1, 5 * 10**18))
        self.assertEqual(runs["1x"]["max_dd_pct"], "25/3")
        self.assertEqual(runs["2x"]["net_return_pct"], "10")
        self.assertEqual(runs["3x"]["net_return_pct"], "-10/3")
        self.assertEqual(rows[0]["venues"]["alpaca"]["runs"]["2x"]["net_return_pct"], "6")
        failed = rows[2]["venues"]["coinbase"]
        self.assertEqual(failed["evaluation"], "FAIL")
        self.assertEqual(failed["runs"]["3x"]["breaker_trips"], 1)
        target = self.out / "results"
        self.assertEqual((target / "leaderboard.json").read_bytes(), result.stdout)
        tables = [line.split("|")[1:-1] for line in (target / "leaderboard.md").read_text().splitlines()
                  if line.startswith("|")]
        cells = {(row[0].strip(), row[1].strip()): [c.strip() for c in row[2:]]
                 for row in tables if len(row) == 8}
        self.assertEqual(cells["reference-6", "1x"],
                         ["10.000000%", "8.333333%", "0", "10.000000%", "8.333333%", "0"])
        for index, row in enumerate(rows, 1):
            for venue, score in row["venues"].items():
                raw = (target / f"report-{venue}-{index:04d}.json").read_bytes()
                self.assertEqual(score["report_sha256"], digest(raw))
                self.assertEqual(json.loads(raw)["source"], venue)
        again = self.root / "reordered"
        second = self.command(*flags[2:], *flags[:2], output=again, legacy=False)
        self.assertEqual((second.returncode, second.stdout), (1, result.stdout))
        self.assertEqual((target / "leaderboard.md").read_bytes(),
                         (again / "results" / "leaderboard.md").read_bytes())

    def test_preflight_every_named_tape_before_any_child(self):
        flags = self.named_tapes()
        self.add("a.json")
        for path in (self.etf, self.crypto, self.alpaca):
            original = path.read_bytes()
            for stamp in (1757548800, 1757548801):
                path.write_bytes(original.replace(b"1757462400", str(stamp).encode()))
                with self.subTest(path=path, stamp=stamp), self.assertRaises(ValueError):
                    runner.run_comparison(self.bin, self.directory, self.etf,
                                          {"coinbase": self.crypto, "alpaca": self.alpaca})
            path.write_bytes(original)
        for args in ((), flags + flags[2:], flags + ("--crypto-tape", self.crypto),
                     (flags[0], self.alpaca), (flags[2], self.crypto)):
            proc = self.command(*args, legacy=False)
            self.assertEqual((proc.returncode, proc.stdout), (2, b""))
        # A valid Coinbase pin cannot be silently reused or stripped for Alpaca.
        self.add("z.json", change=dict(crypto_tape_sha256=digest(self.crypto.read_bytes())))
        self.assertEqual(self.command(*flags, legacy=False).returncode, 2)
        self.assertFalse(self.calls.exists())
        self.assertFalse(self.out.exists())
        ok = self.command(*flags[:2], legacy=False)
        self.assertEqual(ok.returncode, 0, ok.stderr)
        self.assertEqual(decode(ok.stdout)["venue_order"], ["coinbase"])

    def test_unscored_second_venue_cannot_publish_or_reuse_a_score(self):
        flags = self.named_tapes()
        self.add("a.json")
        prior = self.command(*flags, legacy=False)
        self.assertEqual(prior.returncode, 0, prior.stderr)
        for fault, code in ((dict(error=1), 1), (dict(error=7), 7), (dict(rebuild=True), 2),
                            (dict(override=dict(source="coinbase")), 2),
                            (dict(override=dict(cost_profile="wrong")), 2),
                            (dict(code=1, override=dict(runs=[])), 1)):
            self.add("a.json", venues={"alpaca": fault})
            new = self.root / "next"
            result = self.command(*flags, output=new, legacy=False)
            self.assertEqual((result.returncode, result.stdout), (code, b""))
            self.assertFalse(new.exists())
            self.assertNotIn(b"private", result.stderr)
            self.assertEqual((self.out / "results" / "leaderboard.json").read_bytes(), prior.stdout)

    def test_ranking_and_exact_fractions(self):
        # The leading net returns differ after 18 decimal places. The 2x
        # tier is deliberately moved away from index 1 in the highest row.
        self.add("z.json", tier=dict(final_equity="EXACT", max_dd="1/12"),
                 number="550.000000000000000001", shuffle=True)
        self.add("b.json", tier=dict(final_equity=550, max_dd="1/100"))
        self.add("a.json", tier=dict(final_equity=550, max_dd="1/100"))
        self.add("q.json", tier=dict(final_equity=550, max_dd="1/20"))
        self.add("f.json", tier=dict(final_equity="1000/3", max_dd="1/2",
                                     hard=["2025-09-08"], peak=["2025-09-08"]), code=1)
        self.add("c.json", tier=dict(final_equity="1000/3", max_dd="1/2",
                                     hard=["2025-09-08"], peak=["2025-09-07"]), code=1)
        (self.directory / "notes.txt").write_text("ignored")
        result = self.command()
        self.assertEqual(result.returncode, 1, result.stderr)
        self.assertEqual(result.stderr, b"")
        self.assertEqual(self.calls.read_text().splitlines(), sorted(self.config))
        board = decode(result.stdout)
        self.assertEqual(board["status"], "NOT_QUALIFIED")
        self.assertEqual(board["route"], "ROUTE_SHADOW_ONLY")
        self.assertIs(board["tier3_locked"], True)
        self.assertEqual(board["split"], "trainval")
        rows = board["rows"]
        self.assertEqual([r["candidate"] for r in rows], ["z", "a", "b", "q", "f", "c"])
        self.assertEqual(Fraction(rows[0]["net_return_2x"]),
                         Fraction(1, 10) + Fraction(1, 500 * 10**18))
        self.assertEqual(rows[0]["max_dd_2x"], "1/12")
        self.assertEqual(rows[-1]["net_return_2x"], "-1/3")
        self.assertEqual([r["breaker_trips_2x"] for r in rows[-2:]], [1, 2])
        target = self.out / "results"
        self.assertEqual(result.stdout, (target / "leaderboard.json").read_bytes())
        for row in rows:
            raw = (target / row["report"]).read_bytes()
            self.assertEqual(digest(raw), row["report_sha256"])
            self.assertEqual(json.loads(raw)["candidate"], row["candidate"])
            self.assertEqual((target / row["report"]).stat().st_mode & 0o777, 0o600)
        self.assertIn(b'550.000000000000000001', (target / rows[0]["report"]).read_bytes())
        table = (target / "leaderboard.md").read_text()
        self.assertIn("| 1 | z | EVALUATED | 10.000000% | 8.333333% | 0 |", table)
        self.assertIn("| 5 | f | FAIL | -33.333333% | 50.000000% | 1 |", table)
        for lock in ("NOT_QUALIFIED", "ROUTE_SHADOW_ONLY", "tier3_locked: true"):
            self.assertIn(lock, table)
        other = self.root / "again"
        self.assertEqual(self.command(output=other).stdout, result.stdout)
        for file in target.iterdir():
            self.assertEqual(file.read_bytes(), (other / "results" / file.name).read_bytes())

    def test_display_rounding_and_table_safety(self):
        self.assertEqual(runner.percent("1/200000000"), "0.000000%")
        self.assertEqual(runner.percent("3/200000000"), "0.000002%")
        self.assertEqual(runner.percent("-2/3"), "-66.666667%")
        self.add("a ; exit 5.json", change=dict(candidate="A|B <tag> [link](url)"))
        result = self.command()
        self.assertEqual(result.returncode, 0, result.stderr)
        table = (self.out / "results/leaderboard.md").read_text()
        self.assertIn("A&#124;B", table)
        self.assertNotIn("<tag>", table)
        self.assertEqual(self.calls.read_text().splitlines(), ["a ; exit 5.json"])

    def test_empty_and_late_bad_manifest_never_launch(self):
        self.blocked()
        self.add("a.json")
        for bad in (dict(split="holdout"), dict(split=None), dict(schema="other"),
                    dict(allocator="spyscale"), dict(peak_dd_pct="0.15001"),
                    dict(crypto_tape_sha256="0"*64), dict(etf_tape_sha256="a"*64),
                    dict(unknown=True), dict(cost_multipliers=[True, 2, 3])):
            with self.subTest(change=bad):
                self.add("z.json", change=bad)
                self.blocked()
        for raw in (b'{}', b'{"split":"other","split":"trainval"}', b'null', b'[]', b'\xff'):
            (self.directory / "z.json").write_bytes(raw)
            self.blocked()
        invalid = self.command()
        self.assertEqual((invalid.returncode, invalid.stdout), (2, b""))
        self.assertFalse(self.calls.exists())
        self.assertFalse(self.out.exists())

    def test_late_missing_split_blocks_every_child(self):
        self.add("a.json")
        self.add("z.json")
        last = self.directory / "z.json"
        doc = decode(last.read_bytes())
        del doc["split"]
        last.write_bytes(encode(doc))
        result = self.command()
        self.assertEqual((result.returncode, result.stdout), (2, b""))
        self.assertFalse(self.calls.exists())
        self.assertFalse(self.out.exists())

    def test_cutoff_scans_all_sessions_on_both_tapes(self):
        self.add("first.json")
        for path in (self.etf, self.crypto):
            original = path.read_bytes()
            for index in (0, 1):
                for stamp in (1757548800, 1757635200, True, "1757548800", None, 0):
                    tape = decode(original)
                    tape["sessions"][index] = stamp
                    path.write_bytes(encode(tape))
                    self.blocked()
            for raw in (original.replace(b"1757462400", b"1757548800.0"),
                        b'{"sessions":[1757548800],' + original[1:],
                        b'{"Sessions":[1757548800],' + original[1:]):
                path.write_bytes(raw)
                self.blocked()
            path.write_bytes(original)
        self.assertEqual(self.command().returncode, 0)

    def test_tape_shape_and_safety(self):
        self.add("a.json")
        valid = decode(self.crypto.read_bytes())
        for fields in (dict(tier3_locked=1), dict(route="OTHER"), dict(source="coinbase"),
                       dict(sessions=[]), dict(sessions=[1, 1]), dict(bars={}),
                       dict(bars={"BTC/USD": [["1", "2"], {"ts": 1757548800}]}),
                       dict(bars={"BTC/USD": [["1", "2"]]})):
            self.crypto.write_bytes(encode(dict(valid, **fields)))
            self.blocked()

    def test_inputs_are_byte_snapshots(self):
        self.add("z.json", change={"crypto_tape_sha256": digest(self.crypto.read_bytes()).upper()})
        self.add("a.json", replace=True)
        first = self.directory / "a.json"
        first.write_bytes(first.read_bytes() + b"  ")
        last_hash = digest((self.directory / "z.json").read_bytes())
        board = decode(self.command().stdout)
        self.assertEqual([r["manifest_sha256"] for r in board["rows"]],
                         [digest(first.read_bytes()), last_hash])
        self.assertEqual(self.crypto.read_bytes(), b"{}")

    def test_digest_window_and_tampering(self):
        with patch.object(digest_pipeline.intake_cards, "read", return_value=synthetic_ledger().encode()):
            receipt = digest_pipeline.publish(self.directory, encode(
                dict(cards=[card()], manifests=[request(3), request(4)])))
        self.directory /= receipt["proposals_sha256"]
        self.config = {name: {} for name in receipt["manifests"]}
        for name in ("receipt.json", "proposals.json", *self.config):
            path = self.directory / name
            raw = path.read_bytes()
            path.write_bytes(raw + b" " if name != "receipt.json" else b"{}")
            self.blocked()
            path.write_bytes(raw)
        result = self.command()
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(len(decode(result.stdout)["rows"]), 2)

    def test_error_exit_stops_batch_and_suppresses_child_output(self):
        self.add("a.json")
        self.add("c.json")
        for code in (1, 2, 7):
            self.add("b.json", error=code)
            result = self.command()
            self.assertEqual(result.returncode, code)
            self.assertEqual(result.stdout, b"")
            self.assertNotIn(b"private", result.stderr)
            self.assertEqual(self.calls.read_text().splitlines(), ["a.json", "b.json"])
            self.assertFalse(self.out.exists())
            self.calls.unlink()

    def test_invalid_report_never_produces_ranking(self):
        for override in (dict(qualification="QUALIFIED"), dict(route="OTHER"),
                         dict(tier3_locked=1), dict(split="other"), dict(source="alpaca"),
                         dict(candidate="wrong"), dict(enforce_breaker=0),
                         dict(manifest_sha256="a"*64), dict(etf_tape_sha256="b"*64),
                         dict(crypto_tape_sha256="c"*64), dict(status="FAIL"),
                         dict(gates={"all_passed": False}), dict(runs=[])):
            with self.subTest(override=override), self.assertRaises(runner.EvaluatorError):
                self.add("a.json", override=override)
                self.batch()
        for config in (dict(tier=dict(stress=1)), dict(tier=dict(stress=True)),
                       dict(tier=dict(peak=["2025-09-11"])), dict(tier=dict(hard=[1])),
                       dict(tier=dict(max_dd="1/0")), dict(tier=dict(max_dd="2")),
                       dict(tier=dict(final_equity=True)), dict(tier=dict(final_equity="NaN")),
                       dict(tier=dict(final_equity="EXACT"), number="Infinity"),
                       dict(suffix="{}"), dict(repeat=True)):
            self.add("a.json", **config)
            with self.subTest(config=config), self.assertRaises(runner.EvaluatorError):
                self.batch()

    def test_invalid_or_ambiguous_flags_do_not_run(self):
        self.add("a.json")
        for flags in (("--timeout-seconds", "0"), ("--timeout-seconds", "-1"),
                      ("--timeout-seconds", "1", "--timeout-seconds", "2"),
                      ("--manifest-dir", str(self.directory)), ("--etf-tape", str(self.etf)),
                      ("--crypto", str(self.crypto)), ("--unknown", str(self.root))):
            result = self.command(*flags)
            self.assertEqual(result.returncode, 2)
            self.assertNotIn(str(self.root).encode(), result.stderr)
            self.assertFalse(self.calls.exists())
            self.assertFalse(self.out.exists())

    def test_timeout_without_sleep(self):
        self.add("a.json")
        with patch.object(runner.subprocess, "run",
                          side_effect=subprocess.TimeoutExpired("stub", 3)) as run:
            args = ["--gelt-qualify-bin", str(self.bin), "--manifest-dir", str(self.directory),
                    "--etf-tape", str(self.etf), "--crypto-tape", str(self.crypto),
                    "--out", str(self.out), "--timeout-seconds", "3"]
            with patch.object(sys, "stderr"):
                self.assertEqual(runner.main(args), 124)
            self.assertEqual(run.call_args.kwargs["timeout"], 3)
            self.assertFalse(run.call_args.kwargs.get("shell", False))
            self.assertIsInstance(run.call_args.args[0], list)
            self.assertFalse(self.out.exists())
        with self.assertRaises(ValueError):
            self.batch(timeout=0)
        self.assertFalse(self.calls.exists())

    def test_refuse_links_and_catalog_names(self):
        self.add("a.json")
        with patch.object(runner.os, "open", side_effect=AssertionError("unexpected open")):
            for label in ("sealed-holdout-synthetic", "gelt-datalake", "../parent"):
                with self.assertRaises(ValueError):
                    runner.preflight(self.root / label, self.etf, self.crypto)
        link = self.directory / "last.json"
        link.symlink_to(self.directory / "a.json")
        self.blocked()
        link.unlink()
        os.link(self.directory / "a.json", link)
        self.blocked()
        link.unlink()
        linked = self.root / "linked"
        linked.symlink_to(self.directory, target_is_directory=True)
        with self.assertRaises(OSError):
            runner.preflight(linked, self.etf, self.crypto)
        self.etf.unlink()
        self.etf.symlink_to(self.crypto)
        self.blocked()

    def test_publication_does_not_clobber_or_partially_replace(self):
        self.add("a.json")
        files, code = self.batch()
        self.assertEqual(code, 0)
        runner.publish(self.out, files)
        with self.assertRaises(ValueError):
            runner.publish(self.out, {"leaderboard.json": b"changed"})
        self.assertEqual((self.out / "results/leaderboard.json").read_bytes(), files["leaderboard.json"])
        interrupted = self.root / "interrupted"
        with patch.object(os, "rename", side_effect=OSError("interrupted")), self.assertRaises(OSError):
            runner.publish(interrupted, files)
        self.assertFalse((interrupted / "results").exists())
        with self.assertRaises(ValueError):
            runner.publish(interrupted, files)


if __name__ == "__main__":
    unittest.main()
