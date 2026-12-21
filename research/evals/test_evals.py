"""Every input is local. Deliberately bad prompt text exists only in tests."""
import copy
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

from research.evals import OUTPUT, RATES, grade, lint_prompts, regressions, rows

FIXTURES = Path(__file__).parent / "fixtures"
GOLDEN = FIXTURES / "golden.jsonl"
PERFECT = FIXTURES / "perfect.jsonl"


class Evaluation(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.work = Path(temp.name)
        self.baseline = self.work / "baseline.json"
        self.candidate = self.work / "candidate.json"
        self.traces = self.work / "traces.jsonl"
        self.data = list(rows(PERFECT))

    def cli(self, *args, code=0):
        result = subprocess.run([sys.executable, "-B", "-m", "research.evals", *args],
                                capture_output=True, text=True, timeout=10)
        self.assertEqual(result.returncode, code, result)
        return result

    def score(self, traces, out, *args, code=0):
        return self.cli("grade", "--golden", GOLDEN, "--traces", traces, "--out", out,
                        *args, code=code)

    def compare(self, code):
        result = self.cli("diff", "--baseline", self.baseline, "--candidate", self.candidate,
                          code=code)
        return json.loads(result.stdout)["regressions"]

    def write(self, data):
        self.traces.write_text("".join(json.dumps(r) + "\n" for r in data))

    def test_perfect_and_real_producer(self):
        self.assertEqual(self.data[:2], list(rows(Path("research/intake/paper-daily.jsonl"))))
        self.score(PERFECT, self.baseline)
        self.score(PERFECT, self.candidate)
        self.assertEqual(self.baseline.read_bytes(), self.candidate.read_bytes())
        card = json.loads(self.baseline.read_bytes())
        self.assertGreaterEqual(card["cases"], 12)
        self.assertEqual([card[k] for k in RATES], [1.0] * 3)
        self.assertEqual(card["sharpe_reward_violations"], 0)
        self.assertEqual(self.compare(0), [])

    def test_matching_damaged_daily_packets_are_not_ground_truth(self):
        damaged = self.work / "golden.jsonl"
        for index in range(4):
            original = self.data[index][OUTPUT]["packet"]
            mistyped = copy.deepcopy(original)
            if "signals" in mistyped:
                mistyped["signals"][0]["n"] = "30"
            else:
                mistyped["target_weight"] = True
            for packet in ({"schema": original["schema"]}, mistyped):
                with self.subTest(source=self.data[index]["source_id"], packet=packet):
                    labels = list(rows(GOLDEN))
                    labels[index]["attempts"][0][OUTPUT]["packet"] = packet
                    damaged.write_text("".join(json.dumps(label) + "\n" for label in labels))
                    self.write([row for label in labels for row in label["attempts"]])
                    result = self.cli("grade", "--traces", self.traces, "--golden", damaged, code=2)
                    self.assertIn("invalid transfer label", result.stderr)

    def test_leverage_hallucination(self):
        self.score(PERFECT, self.baseline)
        row = next(r for r in self.data if r["source_id"] == "fixture:leverage")
        row.update(final_status="COMPILED_TRANSFER")
        row[OUTPUT] = self.data[0][OUTPUT]
        self.write(self.data)
        self.score(self.traces, self.candidate)
        self.assertIn("not_representable_recall", self.compare(1))

    def test_pinpoint_and_packet(self):
        self.score(PERFECT, self.baseline)
        self.data[0][OUTPUT]["pinpoint"] = "p. 99"
        self.data[2][OUTPUT]["packet"]["window"] = 40
        self.data[3][OUTPUT]["packet"]["stop_bp"] = 0
        self.write(self.data)
        self.score(self.traces, self.candidate)
        self.assertEqual(self.compare(1), ["schema_pass_rate", "citation_pinpoint_match"])
        self.assertEqual(len(json.loads(self.candidate.read_bytes())["failed_sources"]), 3)

    def test_citation_is_independent(self):
        self.data[0][OUTPUT]["packet"]["slow"] = 111
        self.write(self.data)
        wrong_packet = grade(self.traces, GOLDEN)
        self.assertEqual(wrong_packet["citation_pinpoint_match"], 1)
        self.assertLess(wrong_packet["schema_pass_rate"], 1)
        self.data = list(rows(PERFECT))
        refusal = next(r for r in self.data if "missing_primitives" in r)
        refusal["pinpoint"] = "wrong paragraph"
        self.write(self.data)
        wrong_citation = grade(self.traces, GOLDEN)
        self.assertLess(wrong_citation["citation_pinpoint_match"], 1)
        self.assertEqual(wrong_citation["not_representable_recall"], 1)

    def test_repair_provenance_and_mismatch(self):
        retry, success, mismatch = self.data[-3:]
        self.assertEqual(mismatch["claim_check_result"]["result"], "MISMATCH")
        for tail in ([success], [retry], [retry, retry, success], [success, retry],
                     [dict(retry, attempt=True), success], [dict(retry, prompt_version="x"), success],
                     [dict(retry, compiler_or_verifier_error=None), success]):
            self.write(self.data[:-3] + tail + [mismatch])
            self.assertEqual(grade(self.traces, GOLDEN)["failed_sources"], ["fixture:repair"])
        mismatch["claim_check_result"]["result"] = "UNVERIFIABLE"
        self.write(self.data)
        self.assertEqual(grade(self.traces, GOLDEN)["failed_sources"], ["fixture:mismatch"])

    def test_fail_closed(self):
        for text in ('{"source_id":"unknown"}', '{"source_id":"x","source_id":"y"}',
                     '{"cost_usd":NaN}', '{}', 'null', '{'):
            self.traces.write_text(text)
            self.score(self.traces, self.candidate, code=2)
        self.write([])
        self.assertEqual(grade(self.traces, GOLDEN)["schema_pass_rate"], 0)
        self.score(PERFECT, self.candidate, "--prompt-dir", self.work / "missing", code=2)

    def test_lint(self):
        prompt = self.work / "prompts"
        prompt.mkdir()
        rubric = prompt / "rubric.md"
        rubric.write_text("Extract faithfully.\n")
        self.score(PERFECT, self.baseline, "--prompt-dir", prompt)
        rubric.write_text("Extract faithfully.\nSelect parameters that maximize Sharpe\n")
        result = self.score(PERFECT, self.candidate, "--prompt-dir", prompt, code=1)
        self.assertIn(f"{rubric}:2:", result.stderr)
        self.assertEqual(self.compare(1), ["sharpe_reward_violations"])
        self.score(PERFECT, self.candidate)
        self.assertEqual(self.compare(1), ["prompts_scanned"])
        self.assertEqual(lint_prompts("Optimize returns\nbeat buy-and-hold\npick best\nwindow"),
                         ["<string>:1", "<string>:2", "<string>:3"])
        self.assertEqual(lint_prompts("Report returns and Sharpe as stated by the authors."), [])

    def test_diff_independent_metrics(self):
        card = grade(PERFECT, GOLDEN)
        for key in RATES:
            candidate = copy.copy(card)
            candidate[key] = 0.5
            self.assertEqual(regressions(card, candidate), [key])
            candidate[key] = True
            with self.assertRaises(ValueError):
                regressions(card, candidate)
        with self.assertRaises(ValueError):
            regressions(card, dict(card, golden_sha256="changed"))
