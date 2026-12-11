---
title: Offline OpenAI Advisory Boundary and Gross Budget
status: implementation-candidate
created: 2026-12-11
updated: 2026-12-11
---

# Offline OpenAI Advisory Boundary and Gross Budget

## Purpose

Define a small offline/mock boundary for a future advisory evaluator while making
provider dispatch impossible in this candidate. This work does not enable LLM
shadow mode, broker access, orders, credential use, or paid API calls.

## Implemented behavior

- Only `gpt-6-luna`, `gpt-6.1-terra`, and `gpt-6.2-sol` may be pinned in a
  session; the versioned snapshot records the session's model and reasoning
  effort, and the grader verifies those pins against usage metadata.
- The request builder targets the Responses API shape, supplies strict JSON
  schema output, sends no tools and requests `store: false`. It serializes only
  caller-supplied versioned snapshot data; expected grader actions/evidence are
  excluded from model input.
- A non-configurable compile-time false provider-cap verification gate blocks
  dispatch before the injected transport can run. Actual API calls remain
  disabled until a separate reviewed change verifies the isolated provider hard
  cap of at most $100/month. OpenAI documents that hard-limit enforcement can
  lag and recorded spend can slightly exceed the configured amount, so that
  limit is only a billing backstop. The persistent $90 reservation ledger is
  implemented and tested as the intended application admission gate, but it is
  not yet called by `Adapter.Evaluate`; the compile-time false gate currently
  prevents all transport dispatch. Future API enablement is blocked until the
  adapter reserves atomically before transport, retains unknown outcomes, and
  requires a distinct reservation for each explicit retry.
- SQLite persists conservative gross reservations in integer microUSD under a
  fixed $90/month UTC calendar cap. Reservation admission and receipt insertion
  are atomic across independent Store instances. Retries use distinct IDs;
  unknown outcomes retain reservations until explicit reconciliation. These
  store invariants are tested independently of the disabled adapter. No current
  API-backed execution path is included.
- Mock response receipts preserve returned model, pinned effort, latency,
  estimated/actual microUSD, input/output, cached-input and reasoning tokens,
  plus billed input/output token counts. The SQLite usage receipt persists
  model, effort, latency, estimated microUSD, token counts, and snapshot version;
  reconciled actual gross microUSD is persisted separately on the associated
  budget reservation. Grading rejects a usage receipt from a different
  snapshot. Both records exclude prompt/response text.
- A deterministic offline grader rejects malformed proposals, mandate mismatch,
  risk-veto violation, stale or incomplete non-abstaining actions, and unknown
  evidence IDs. It scores abstention, evidence fidelity, decision consistency,
  latency, estimated cost, and actual cost as separate values. It has no P/L
  input or score.
- Proposal decoding requires exact schema keys and JSON types, rejects null
  arrays and duplicate/case-folded keys, and bounds proposal bytes. The mock
  Responses envelope is bounded and rejects duplicate/case-folded keys,
  case-variant aliases for consumed fields, malformed usage detail, and
  unexpected tool-call or refusal output blocks.
- A versioned saved evaluation fixture stores grader-only expected action and
  evidence IDs separately from the model-visible snapshot. A recorded/mock
  Responses envelope can be decoded and graded deterministically without a
  transport. Cost estimation uses the supplied versioned rate card, total
  input/output tokens, and bounded maxima; cached tokens receive no assumed
  discount.
- Rate-based cost estimation requires a supplied version/source and positive
  price and maximum-token bounds. It does not fetch or infer rates.

## Changed files

- `pkg/ai/responses_boundary.go`
- `pkg/ai/responses_boundary_test.go`
- `pkg/ai/evaluation.go`
- `pkg/ai/strict_json.go`
- `pkg/ai/testdata/gelt-ai-evaluation-fixture.v1.json.fixture`
- `pkg/store/sqlite.go`
- `pkg/store/ai_budget.go`
- `pkg/store/ai_budget_test.go`
- `docs/specs/Offline-OpenAI-Advisory-Budget-Boundary.md`

OpenAI's [Spend limits documentation](https://developers.openai.com/api/docs/guides/spend-limits)
says enforcement is not instantaneous and tracked spend can slightly exceed a
configured hard limit. That is why API dispatch stays disabled until a provider
backstop is verified, while the local atomic ledger fails closed at its $90
internal stop.

## Verification

`GOTOOLCHAIN=go1.26.12 GOCACHE=/home/zack/.cache/dev-tmp/gelt-ai-go-cache go test -count=1 -p 2 ./pkg/ai ./pkg/store` passed after the saved-fixture and proposal-decoding changes. `GOTOOLCHAIN=go1.26.12 go vet -p 2 ./pkg/ai ./pkg/store` and `git diff --check` passed.
Coverage includes fixed model/effort allowlisting and snapshot pinning, strict
tool-free Responses request construction, dispatch blocked before the injected
transport, mock response usage capture, exact-key/duplicate-rejecting proposal
decoding, fail-closed mock envelope parsing, rejection of tool-call/refusal outputs,
deterministic grader safety and score channels, a saved versioned fixture with
expected labels kept out of model input, conservative token-cost estimation,
cost-bound rejection, exact billed-token receipt validation, SQLite restart and
unknown-outcome retention, separate retry reservations, UTC month rollover,
concurrent reservations through two independent Store instances, and exact
$89.25 spent/reserved plus concurrent $0.50 near-cap admissions. The lost-
response restart case retains its reservation, rejects request-ID reuse, and
requires each explicit retry to reserve separately. Initial
independent reviews found parser strictness and receipt-accounting issues; those
were corrected and focused regressions were added. Final independent functional
and adversarial source reviews found no remaining findings. No live API,
broker/provider, credential, order, hosted CI, race-suite, or full-repository
command was run for this candidate.

## Remaining gates

The provider hard cap has not been verified, so dispatch remains blocked. Any
future API-backed observation mode requires the shared reservation ledger to
be wired as a pre-transport hard admission gate, separate review, verified
isolated project/key cap, owner authorization, and explicit operational
enablement. The reservation tests do not establish that missing adapter
integration. No paper-action or deployment integration is included.
