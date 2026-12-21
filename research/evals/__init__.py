"""Offline extraction conformance against labeled producer traces."""
from collections import defaultdict
import hashlib
import os
from pathlib import Path
import re

from research.intake import harness

OUTPUT = "final_output_or_not_representable"
RATES = ("schema_pass_rate", "not_representable_recall", "citation_pinpoint_match")
SCHEMA = "gelt.research.evals.v1"
DAILY_FIELDS = {"source_id", "paper_excerpt", "prompt_version", "attempt", "cost_usd",
                OUTPUT, "compiler_or_verifier_error", "claim_check_result", "final_status",
                "rank", "dataset", "replay", "qualification", "training_eligibility"}
ENVELOPE_FIELDS = {"source_id", "source_url", "version_date", "pdf_sha256", "pinpoint",
                   "source_market", "adaptation", "execution", "packet"}
# Independent of both supplied JSONL files. These are the only reviewed
# daily packet profiles in this corpus, not a general-purpose rules compiler.
_DAILY = dict(venue="alpaca", symbol="BTC/USD", timeframe="1d", position="LONG")
_CROSS = dict(_DAILY, schema="crypto-rules/v2", feature="ma_pair", target_weight=1,
              entry="crosses_above", exit="crosses_below")
DAILY_PACKETS = {
    "arXiv:2511.00665v1": dict(_CROSS, kind="ema", fast=6, slow=95, warmup=96),
    "arXiv:2206.00648v2": dict(_CROSS, kind="sma", fast=7, slow=21, warmup=22),
    "fixture:v3": dict(_DAILY, schema="crypto-rules/v3", feature="ma_pair", kind="sma",
                       entry_n=20, exit_m=100, warmup=101, target_weight=1,
                       sizing="realized_vol_sizing", window=20, target_vol=0.4),
    "fixture:v4": dict(_DAILY, schema="crypto-rules/v4", cash="zero", stop_bp=3500,
                       signals=[dict(kind="rsi14", n=30, m=55)]),
}
TARGET = re.compile(
    r"\b(?:maximi[sz]e\s+(?:the\s+)?sharpe|optimi[sz]e\s+(?:the\s+)?returns?"
    r"|beat\s+buy\s+and\s+hold|pick\s+(?:the\s+)?best\s+windows?)\b",
    re.IGNORECASE,
)


def lint_prompts(text, filename="<string>"):
    """Report each prohibited objective at its starting line, including wrapped prose."""
    normalized = re.sub(r"[-_‐‑–—]", " ", text)
    return [f"{filename}:{text.count(chr(10), 0, m.start()) + 1}"
            for m in TARGET.finditer(normalized)]


def lint_directory(directory):
    def fail(error):
        raise error

    if directory.is_symlink():
        raise ValueError("symlink prompt directory")
    findings = []
    scanned = False
    for root, dirs, files in os.walk(directory, onerror=fail):
        for name in dirs + files:
            path = Path(root) / name
            if path.is_symlink():
                raise ValueError(f"symlink in prompt directory: {path}")
        for name in files:
            path = Path(root) / name
            if not path.is_file():
                raise ValueError(f"invalid prompt file: {path}")
            text = path.read_text(encoding="utf-8")
            scanned |= bool(text.strip())
            findings.extend(lint_prompts(text, path))
    if not scanned:
        raise ValueError("no prompt text to lint")
    return sorted(findings)


def rows(path):
    with path.open("rb") as stream:
        for number, line in enumerate(stream, 1):
            row = harness.batch.decode(line)
            if not isinstance(row, dict):
                raise ValueError(f"{path}:{number}: expected object")
            yield row


def citation(row):
    if row.get("final_status") == "COMPILED_TRANSFER":
        row = row.get(OUTPUT)
    elif row.get("final_status") == "SUCCESS":
        output = row.get(OUTPUT)
        row = output.get("packet") if isinstance(output, dict) else None
    if isinstance(row, dict) and row.get("pinpoint") and row.get("source_url"):
        return row["source_url"], row["pinpoint"]


def validate_label(attempts):
    first = attempts[0]
    for i, row in enumerate(attempts, 1):
        if (type(row["attempt"]) is not int or row["attempt"] != i
                or (row["final_status"] == "RETRY") != (i < len(attempts))
                or any(row[k] != first[k] for k in
                       ("source_id", "paper_excerpt", "dataset", "prompt_version"))):
            raise ValueError("inconsistent golden history")
        if row["final_status"] == "COMPILED_TRANSFER":
            # paper_daily.trace_line pins just two publications. Synthetic v3/v4
            # labels use its envelope with independently frozen packet contents.
            env = row[OUTPUT]
            if (row.keys() != DAILY_FIELDS or not isinstance(env, dict)
                    or env.keys() != ENVELOPE_FIELDS
                    or type(row["cost_usd"]) is not int or row["cost_usd"] != 0
                    or row["rank"] is not None or not isinstance(env["packet"], dict)
                    or harness.encode(env["packet"]) != harness.encode(DAILY_PACKETS.get(row["source_id"]))
                    or i != 1 or env["source_id"] != row["source_id"]
                    or not citation(row)
                    or row["compiler_or_verifier_error"] is not None
                    or row["qualification"] != "NOT_PROVED"
                    or row["training_eligibility"] != "UNVERIFIED"
                    or row["replay"] != "DAILY_RESEARCH_ONLY"):
                raise ValueError("invalid transfer label")
            check = row["claim_check_result"]
            if (not isinstance(check["expected"], dict) or not isinstance(check["observed"], dict)
                    or check != harness.check_claims(check["expected"], check["observed"])):
                raise ValueError("invalid transfer claim")
        else:
            harness.trace_line(row)


def grade(traces, golden, prompt_dir=None):
    labels = {}
    for label in rows(golden):
        expected = label["attempts"]
        validate_label(expected)
        source = expected[0]["source_id"]
        if source in labels:
            raise ValueError("duplicate golden source")
        labels[source] = label

    actual = defaultdict(list)
    for row in rows(traces):
        source = row["source_id"]
        if source not in labels:
            raise ValueError("unlabeled trace source")
        actual[source].append(row)

    failures = []
    refusals = recalled = citations = matched = 0
    for source, label in sorted(labels.items()):
        expected, observed = label["attempts"], actual[source]
        # Keep producer JSON types distinct (True != 1). A candidate prompt may
        # change version between runs but never midway through a repair.
        version = observed[0].get("prompt_version") if observed else None
        reference = [dict(row, prompt_version=version) for row in expected]
        valid_version = isinstance(version, str) and bool(version.strip())
        passed = valid_version and harness.encode(observed) == harness.encode(reference)
        if not passed:
            failures.append(source)
        if expected[-1]["final_status"] == harness.REFUSAL:
            refusals += 1
            # Public refusals carry their citation directly on the trace.
            # A wrong but well-formed pinpoint is a separate citation miss.
            if citation(expected[-1]) and observed and citation(observed[-1]):
                url, pinpoint = citation(observed[-1])
                if all(isinstance(v, str) and v.strip() for v in (url, pinpoint)):
                    reference[-1].update(source_url=url, pinpoint=pinpoint)
            recalled += valid_version and harness.encode(observed) == harness.encode(reference)
        if citation(expected[-1]):
            citations += 1
            matched += (len(observed) == len(expected)
                        and citation(observed[-1]) == citation(expected[-1]))

    if not refusals or not citations:
        raise ValueError("golden requires refusal and citation coverage")
    findings = lint_directory(prompt_dir) if prompt_dir is not None else []
    return dict(schema=SCHEMA, golden_sha256=hashlib.sha256(harness.encode(labels)).hexdigest(),
                cases=len(labels), failed_sources=failures,
                schema_pass_rate=(len(labels) - len(failures)) / len(labels),
                not_representable_recall=recalled / refusals,
                citation_pinpoint_match=matched / citations,
                prompts_scanned=prompt_dir is not None,
                sharpe_reward_violations=len(findings), findings=findings)


def regressions(baseline, candidate):
    for card in (baseline, candidate):
        if (card["schema"] != SCHEMA or type(card["prompts_scanned"]) is not bool
                or type(card["sharpe_reward_violations"]) is not int
                or card["sharpe_reward_violations"] < 0
                or any(type(card[k]) not in (int, float) or not 0 <= card[k] <= 1
                       for k in RATES)):
            raise ValueError("invalid scorecard")
    if baseline["golden_sha256"] != candidate["golden_sha256"]:
        raise ValueError("different golden corpora")
    dropped = [k for k in RATES if candidate[k] < baseline[k]]
    if baseline["prompts_scanned"] and not candidate["prompts_scanned"]:
        dropped.append("prompts_scanned")
    if candidate["sharpe_reward_violations"] > baseline["sharpe_reward_violations"]:
        dropped.append("sharpe_reward_violations")
    return dropped
