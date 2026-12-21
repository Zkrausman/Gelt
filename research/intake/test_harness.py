"""Offline integration with the real registry and causal CLI."""
import copy
import io
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import Mock, patch

HERE = Path("research/intake")
sys.path.insert(0, str(HERE.resolve()))
import harness as h


class PublicSweep(unittest.TestCase):
    def test_batch_two(self):
        seen = set()
        for name, count in (("public-sweep.jsonl", 17), ("public-sweep-batch2.jsonl", 9)):
            lines = (HERE / name).read_bytes().splitlines(keepends=True)
            self.assertEqual(len(lines), count)
            for line in lines:
                row = h.batch.decode(line)
                self.assertEqual(h.trace_line(row), line)
                self.assertEqual(row["final_status"], h.REFUSAL)
                identity = row["source_id"]
                if identity.startswith("arXiv:"):
                    identity = identity.rsplit("v", 1)[0]
                self.assertNotIn(identity, seen)
                self.assertNotIn(row["title"].casefold(), seen)
                seen.update((identity, row["title"].casefold()))

    def test_source_profiles(self):
        arxiv, text, pdf = map(h.batch.decode, (HERE / "public-sweep-batch2.jsonl").read_bytes().splitlines()[:3])
        for row, changes in (
                (arxiv, {"pdf_sha256": None}), (arxiv, {"source_form": "public-text"}),
                (arxiv, {"source_id": text["source_id"], "source_url": text["source_url"]}),
                (text, {"source_url": pdf["source_url"]}), (text, {"source_form": "pdf"}),
                (text, {"source_id": "doi:bad", "source_url": "https://doi.org/bad"}),
                (text, {"subject": "q-fin.ST"}), (text, {"version_date": "2026-02-30"}),
                (text, {"prompt_version": "public-sweep-v1"}), (text, {"rank": 1}),
                (pdf, {"source_form": "public-text"}), (pdf, {"pdf_sha256": None}),
                (pdf, {"pdf_sha256": "bad"}), (pdf, {"replay": "PASS"}),
                (pdf, {"claim_check_result": h.check_claims({}, {"bars": 2})})):
            with self.subTest(changes=changes), self.assertRaises(ValueError):
                h.trace_line({**row, **changes})

    def test_refusals(self):
        lines = (HERE / "public-sweep.jsonl").read_bytes().splitlines(keepends=True)
        self.assertEqual(len(lines), 17)
        for line in lines:
            row = h.batch.decode(line)
            self.assertEqual(h.trace_line(row), line)
            self.assertEqual(row["final_status"], h.REFUSAL)
        fabricated = h.check_claims(row["claim_check_result"]["expected"], {"bars": 2})
        for key, value in (("claim_check_result", fabricated), ("dataset", "invented-fixture"),
                           ("score", 0), ("rank", 1), ("cost_usd", True), ("attempt", 2),
                           ("missing_primitives", []), ("replay", "PASS"), ("source_url", "x"),
                           ("final_status", "SUCCESS"), ("training_eligibility", "VERIFIED")):
            with self.subTest(key=key), self.assertRaises(ValueError):
                h.trace_line({**row, key: value})


class Harness(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        tmp = tempfile.TemporaryDirectory()
        cls.addClassCleanup(tmp.cleanup)
        cls.directory = Path(tmp.name)
        h.batch.build(cls.directory)
        with (h.FIXTURE / "claims.jsonl").open("rb") as corpus:
            cls.lead = next(h.papers(corpus))
        cls.good = h.FixtureExtractor().extract(cls.lead, None)

    def run_item(self, *responses, lead=None, limit=2):
        plugin = Mock()
        plugin.extract.side_effect = responses
        rows = list(h.attempts(self.lead if lead is None else lead, plugin, self.directory, limit))
        for row in rows:
            self.assertEqual(json.loads(h.trace_line(row)), row)
        return rows, [call.args[1] for call in plugin.extract.call_args_list]

    def test_cli(self):
        command = [sys.executable, "-I", "-S", "-B", HERE / "harness.py"]
        raw = subprocess.check_output(command)
        self.assertEqual(raw, subprocess.check_output(command))
        rows = [json.loads(line) for line in raw.splitlines()]
        self.assertEqual(raw, b"".join(h.trace_line(row) for row in rows))
        self.assertEqual([(r["attempt"], r["final_status"], r["claim_check_result"]["result"])
                          for r in rows], [(1, "SUCCESS", "MATCH"), (1, "RETRY", "UNVERIFIABLE"),
                                           (2, "SUCCESS", "MATCH"), (1, h.REFUSAL, "UNVERIFIABLE"),
                                           (1, "SUCCESS", "MISMATCH")])
        self.assertEqual(rows[1]["compiler_or_verifier_error"], "invalid_rules")
        self.assertEqual(rows[-1]["claim_check_result"]["failed"], ["direction", "max_turnover_bps"])
        observed = rows[0]["claim_check_result"]["observed"]
        self.assertEqual((observed["bars"], observed["gross_units"], observed["loss_units"]),
                         (2, 997506234, 0))
        self.assertAlmostEqual(observed["close_return"], .05)
        for row in rows:
            self.assertIsNone(row["rank"])
            self.assertEqual(row["cost_usd"], 0)
        incomplete = h.check_claims({}, {"bars": 2})
        with self.assertRaises(ValueError):
            h.trace_line({**rows[0], "claim_check_result": incomplete})
        for key in observed:
            partial = {k: v for k, v in observed.items() if k != key}
            with self.subTest(missing=key), self.assertRaises(ValueError):
                h.trace_line({**rows[0], "claim_check_result": h.check_claims({}, partial)})
        for change in ({"attempt": True}, {"cost_usd": 1}, {"rank": 1}, {"final_status": "PASS"},
                       {"claim_check_result": {}}, {"compiler_or_verifier_error": "raw message"}):
            with self.assertRaises(ValueError):
                h.trace_line({**rows[0], **change})
        for key in rows[0]:
            with self.assertRaises(ValueError):
                h.trace_line({k: v for k, v in rows[0].items() if k != key})

    def test_isolation(self):
        for bad in (None, [], b'{"X":1,"x":2}', b'"\\ud800"', b"1e999", b"[" * 2000,
                    b"x" * (h.batch.LIMIT + 1), RuntimeError("sensitive")):
            rows, calls = self.run_item(bad, self.good)
            self.assertEqual(calls, [None])
            self.assertEqual(rows[0]["final_status"], "FAILED")
            self.assertNotIn(b"sensitive", h.trace_line(rows[0]))
        for bad in ([], {"claims": {}}, {**self.lead, "claims": {"direction": True}}):
            rows, calls = self.run_item(self.good, lead=bad)
            self.assertEqual(calls, [])
            self.assertEqual(rows[0]["compiler_or_verifier_error"], "invalid_paper")
        stream = io.BytesIO(b"bad\n" + b"x" * (2 * h.batch.LIMIT) + b"\n" + h.encode(self.lead))
        self.assertEqual(list(h.papers(stream)), [None, None, self.lead])
        rows, calls = self.run_item(self.good)
        self.assertEqual(calls, [None])
        self.assertEqual(rows[0]["final_status"], "SUCCESS")

    def test_feedback_and_bound(self):
        changed = json.loads(self.good)
        changed["packet"]["pinpoint"] = "sensitive"
        rows, calls = self.run_item(h.encode(changed), self.good)
        self.assertEqual(calls, [None, "citation_mismatch"])
        self.assertNotIn(b"sensitive", h.trace_line(rows[0]))
        self.assertEqual(rows[-1]["final_status"], "SUCCESS")
        rows, calls = self.run_item(*([b"{}"] * 5), limit=4)
        self.assertEqual(calls, [None] + ["invalid_schema"] * 3)
        self.assertEqual(rows[-1]["final_status"], "FAILED")
        for limit in (0, 5, True):
            with self.assertRaises(ValueError):
                self.run_item(self.good, limit=limit)

    def test_evidence_never_repairs(self):
        lead = copy.deepcopy(self.lead)
        lead["claims"].update(asset="ETH/USD", timeframe="1d", regime_sign=-1, max_turnover_bps=9975)
        rows, calls = self.run_item(self.good, self.good, lead=lead)
        self.assertEqual(calls, [None])
        check = rows[0]["claim_check_result"]
        self.assertEqual(check["failed"], ["asset", "timeframe", "regime_sign", "max_turnover_bps"])
        observed = dict(check["observed"], loss_units=2, peak_units=100)
        self.assertEqual(h.check_claims(self.lead["claims"], observed)["result"], "MATCH")
        observed["loss_units"] = 3
        self.assertEqual(h.check_claims(self.lead["claims"], observed)["failed"], ["max_drawdown_bps"])
        self.assertEqual(h.check_claims({}, observed)["result"], "UNVERIFIABLE")
        with patch.object(h.batch, "FIXTURE_PIN", "0" * 64):
            rows, calls = self.run_item(self.good, self.good)
        self.assertEqual(calls, [None])
        self.assertEqual(rows[0]["claim_check_result"]["result"], "UNVERIFIABLE")
        changed = json.loads(self.good)
        changed["packet"]["rights"] = "synthetic-only"
        changed["packet"]["hypothesis"] = "sensitive"
        rows, calls = self.run_item(h.encode(changed), self.good, lead=lead)
        self.assertEqual(calls, [None])
        self.assertEqual(rows[0]["compiler_or_verifier_error"], "no_pinned_replay")
        self.assertNotIn(b"sensitive", h.trace_line(rows[0]))
        self.assertEqual(rows[0]["claim_check_result"]["result"], "MISMATCH")


if __name__ == "__main__":
    unittest.main()
