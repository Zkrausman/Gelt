---
type: Specification
title: Offline extraction golden eval and prompt lint
ticket: FLEET-551
status: offline-tested
activation: false
---

# Scope and files

- `research/evals/__init__.py` grades labeled histories and lints prompt text.
- `research/evals/__main__.py` provides grade and diff.
- `research/evals/fixtures/golden.jsonl` labels 13 sources. Each case contains
  an ordered `attempts` array of reference traces. `perfect.jsonl` flattens
  these into 14 candidate rows for an offline smoke test.
- `research/evals/test_evals.py` tests the public CLI and scoring invariants.
- `docs/specs/FLEET-551.md` records provenance, limits and checks.

## Contracts

The JSONL producers are intake's `harness.attempts`, `harness.trace_line` and
`paper_daily.trace`. Paper2Agent delivery and verify handle a separate tool
evidence document. The grader reuses intake's strict decoder, trace validator
and claim checks. It reads no model output beyond the supplied files.

The v2 examples are the two checked-in daily transfers. The public refusal
is the first Batch 2 sweep row. The synthetic v3 and v4 cases use daily
envelope fields, invented sources and packets from the realized-volatility
example in `research/portfolio/main_test.go` and RSI case in
`pkg/rules/v4_test.go`. No published daily transfer or compilation is
claimed for either. Synthetic refusals cover leverage, shorting, unknown
assets, intraday stops, future bars and omitted mandatory fees. These are
predeclared extraction decisions. There is no fee field added to traces.

The repair and counterclaim cases are synthetic expectations for the
invented intake fixture. They use `fixture/claims.jsonl`, the native BTC
packet, pinned plan and tape, and the expected first decision and gross
units in `test_harness.py`. The 105/100 close ratio gives a positive signal.
The starting 1,000,000,000 units fund 997,506,234 gross plus the rounded-up
25 bp fee. At a 100.05 entry and 101 mark, the expected peak rounds to
1,006,977,807 units. These are reference calculations, not a replay receipt.
A successful extraction can produce MISMATCH. Incomplete evidence produces
UNVERIFIABLE, including the daily examples and the first repair attempt.

## Scoring

Group by source in input attempt order. A schema pass requires exact typed
agreement with the labeled history, including packet, provenance and claims.
A nonblank prompt version may change across runs but must be stable within
a history. Missing, repeated, reordered and mixed attempts lose credit.
Unknown sources and invalid JSON fail the input. Refusal recall counts
conforming refusals among all labeled refusals, independently of changes
to nonblank public citation text. Citation accuracy compares the final
URL and pinpoint at the producer location for citation-bearing cases with
the expected attempt count. All denominators come from the golden file.

Optional prompt lint scans every UTF-8 file recursively in the supplied
prompt/rubric directory. Keep tests and evaluation inputs separate. This
is a lexical check for explicit targets, including wrapped prose. Grade
writes a scorecard even on lint violations and exits 1 with file and line.
Omitted scans are marked explicitly. Diff exits 1 on lower rates, more
violations or lost lint coverage. Input errors and incomparable golden
digests exit 2. No scores grant training, promotion or execution authority.

## Offline verification

From the checkout root, use a temporary directory for generated cards.

```sh
d=$(mktemp -d)
python3 -m unittest discover -s research/evals
python3 -m research.evals grade --traces research/evals/fixtures/perfect.jsonl --golden research/evals/fixtures/golden.jsonl --out "$d/card.json"
python3 -m research.evals diff --baseline "$d/card.json" --candidate "$d/card.json"
```

Eight focused tests exercise deterministic perfect scores, deliberate
leverage hallucination, wrong citations and packets, repair and claim
mutations, malformed inputs, prompt lint and independent metric gates.
No Go compilation, hosted extraction, network or paid calls are required.
