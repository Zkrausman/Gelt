"""Grade invented refusal records without reading the reference corpus."""
import json
import math
from pathlib import Path
import socket
import sys
import tempfile
import unittest
from unittest.mock import patch

with patch.object(sys, "path", sys.path.copy()):
    from research import evals


def setUpModule():
    # Also enforce offline operation when run outside the isolated test runner.
    for name in ("socket", "create_connection", "getaddrinfo"):
        guard = patch.object(socket, name, side_effect=AssertionError("offline tests only"))
        guard.start()
        unittest.addModuleCleanup(guard.stop)


def refusal(name):
    doi = "10.9999/fixture-" + name
    claims = dict(asset="synthetic", timeframe="daily")
    return dict(source_id="doi:" + doi, title="Invented " + name,
                source_url="https://doi.org/" + doi, pinpoint="Section 1",
                version_date="2024-01-01", subject="journal-article", pdf_sha256=None,
                source_form="public-text", missing_primitives=["fixture_signal"],
                score=None, replay="NOT_PROVED", training_eligibility="UNVERIFIED",
                dataset="public-paper-paraphrase", prompt_version="public-doi-v1",
                paper_excerpt="Synthetic example", attempt=1, cost_usd=0, rank=None,
                final_status="NOT_REPRESENTABLE", compiler_or_verifier_error=None,
                final_output_or_not_representable="NOT_REPRESENTABLE",
                claim_check_result=evals.harness.check_claims(claims, {}))


def write_rows(path, rows):
    path.write_text("".join(json.dumps(row) + "\n" for row in rows), encoding="utf-8")


class EvaluationEdges(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.golden = Path(tmp.name) / "golden.jsonl"
        self.traces = Path(tmp.name) / "traces.jsonl"
        self.rows = [refusal("z"), refusal("a")]
        write_rows(self.golden, [dict(attempts=[row]) for row in self.rows])
        write_rows(self.traces, self.rows)

    def test_invalid_golden_fields(self):
        for field, value, reason in (("attempt", True, "inconsistent golden history"),
                                     ("pdf_sha256", "invalid", "invalid public refusal")):
            changed = dict(self.rows[0], **{field: value})
            write_rows(self.golden, [dict(attempts=[changed]), dict(attempts=[self.rows[1]])])
            with self.subTest(field=field), self.assertRaisesRegex(ValueError, reason):
                evals.grade(self.traces, self.golden)
        write_rows(self.golden, [{}])
        with self.assertRaisesRegex(KeyError, "attempts"):
            evals.grade(self.traces, self.golden)

    def test_scoring_order_and_missing_candidate_fields(self):
        perfect = evals.grade(self.traces, self.golden)
        self.assertEqual([perfect[key] for key in evals.RATES], [1, 1, 1])
        del self.rows[0]["pinpoint"]
        self.rows[1]["attempt"] = True
        write_rows(self.traces, self.rows)
        card = evals.grade(self.traces, self.golden)
        self.assertEqual(card["failed_sources"], sorted(row["source_id"] for row in self.rows))
        self.assertEqual([card[key] for key in evals.RATES], [0, 0, .5])
        write_rows(self.traces, reversed(self.rows))
        self.assertEqual(json.dumps(card, allow_nan=False),
                         json.dumps(evals.grade(self.traces, self.golden), allow_nan=False))

    def test_prohibited_objective_boundary(self):
        self.assertEqual(evals.lint_prompts("Report Sharpe and returns."), [])
        self.assertEqual(evals.lint_prompts("Report.\nMaximize the\nSharpe.\nPick the best window.",
                                            "fixture"), ["fixture:2", "fixture:4"])

    def test_strict_regression_thresholds(self):
        baseline = evals.grade(self.traces, self.golden)
        self.assertEqual(evals.regressions(baseline, baseline.copy()), [])
        for key in evals.RATES:
            candidate = dict(baseline, **{key: math.nextafter(1., 0.)})
            self.assertEqual(evals.regressions(baseline, candidate), [key])
        violation = dict(baseline, sharpe_reward_violations=1)
        self.assertEqual(evals.regressions(baseline, violation), ["sharpe_reward_violations"])
        self.assertEqual(evals.regressions(violation, baseline), [])
        self.assertEqual(evals.regressions(dict(baseline, prompts_scanned=True), baseline),
                         ["prompts_scanned"])
