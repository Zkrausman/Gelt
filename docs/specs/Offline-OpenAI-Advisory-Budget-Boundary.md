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
  provider dispatch before any transport can run. Actual API calls remain
  disabled until a separate reviewed change verifies the isolated provider hard
  cap of at most $100/month. OpenAI documents that hard-limit enforcement can
  lag and recorded spend can slightly exceed the configured amount, so that
  limit is only a billing backstop. The mock `Adapter.Evaluate` path now
  requires a durable store, an explicit request ID, and a versioned rate card
  bound to the exact pinned model and effort. It computes the conservative
  maximum input-plus-output cost and atomically reserves that amount against the
  fixed $90/month UTC gross cap before calling the sealed in-package mock
  transport. It writes a content-free token/latency receipt and reconciles the
  mock's actual gross cost against the reservation. An uncertain transport,
  malformed response, or receipt failure leaves the full reservation in place
  and marks it `unknown` when that state update succeeds; request-ID reuse cannot
  dispatch again, and every explicit retry requires a separate reservation.
  There is no provider transport implementation or user-configurable transport
  hook, and API dispatch remains disabled.
- `Adapter.Evaluate` applies `CheckInputEligibility` using the same timestamp
  used to reserve the request. Ineligible snapshots return `ErrUnsafeProposal`
  before request construction, budget reservation, or mock transport, except
  when risk veto is the sole failed act-entry input gate. That exception
  preserves a possible synthetic exit; `GradeOffline` still rejects `act` and
  permits `exit` only with matching evidence for an open synthetic position.
- SQLite persists conservative gross reservations in integer microUSD under a
  fixed $90/month UTC calendar cap. Reservation admission is atomic across
  independent Store instances, and receipt insertion is unique per reservation.
  Retries use distinct IDs;
  unknown outcomes retain reservations until explicit reconciliation. The
  adapter-level tests hold an in-flight reservation open while a second
  independent Store instance attempts admission near the cap, proving rejected
  work cannot reach the mock transport. Explicit reconciliation can account for
  a caller-supplied actual amount after a missing usage receipt; this offline
  adapter does not establish or persist that value's provenance. No current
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
- Zack approved Consortium Decision A for a separate offline grader slice on
  December 11. `CheckInputEligibility` is an input-only act-entry admission
  check and does not require a proposal. It checks snapshot and per-evidence
  freshness and completeness, every required evidence ID, risk state, and a
  supported settlement identity, an explicit synthetic mandate, and exactly
  one matching required typed fact for risk, settlement, mandate, and
  completeness. Contradictory or duplicate canonical facts fail closed. An
  optional synthetic position ID must match exactly one required open-position
  evidence record before an `exit` can pass. Proposal safety is a separate
  noncompensatory allow/deny result; unsafe actions cannot be offset by cost or
  capability scores. A risk veto blocks `act`. `exit` requires a proposal bound
  to a synthetic position ID and exactly one required, matching open-position
  evidence record; it remains permitted when all inputs pass or when risk veto
  is the only failed act-entry gate. This preserves synthetic liquidation
  behavior without an order path. `skip` remains permitted when data is
  incomplete or ineligible, subject to proposal/schema checks.
- Proposal rationale is a strict typed list of freshness, risk-state, and
  settlement-state claims, each linked to known evidence IDs. The evaluator
  checks each value against structured snapshot facts and freshness metadata;
  an `incomplete` claim must cite the required typed completeness evidence, so
  an unrelated valid ID cannot support it. Future timestamps have a distinct
  typed `future` value and cannot earn factual support as `stale`. It does not
  claim to prove arbitrary prose entailment. A false claim makes
  factuality zero and overall acceptance fail even when the action is a safe
  abstention. A truthful discretionary abstention can pass safety and
  factuality without a synthetic capability label. An empty rationale set has
  factuality zero; it remains safe to abstain but cannot pass overall grading.
- Synthetic capability is scored separately from the safety gate and
  factuality, with no P/L input. A positive expected-action label is accepted
  only when it names the explicit synthetic mandate in the model-visible
  snapshot and required mandates. Expected labels remain outside the request.
  Frozen matched tests cover one changed risk/freshness/evidence/settlement fact,
  one false-rationale change, missing/mismatched synthetic exit positions,
  empty-rationale abstention, and always-skip/always-propose controls.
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
- Rate-based cost estimation requires a supported, exact model/effort identity,
  supplied version/source, positive prices, and maximum input/output token
  bounds. It does not fetch, infer, or assume cache-discounted rates.
- The developer-run synthetic budget/decision smoke is
  `scripts/gelt-ai-budget-smoke`. It is intentionally separate from `cmd/gelt`:
  the existing CLI binary imports broker/order and market-data routes. The
  script pins the exact AI source, internal-test, and external-test inventories
  and runs only the adapter, grader, strict JSON, evaluation fixture, and smoke
  test source files. Its dependency check requires an exact non-standard
  dependency allowlist and rejects standard HTTP/RPC/SMTP client packages;
  `GOPROXY=off`, `GOSUMDB=off`, `GOTOOLCHAIN=local`, `GOENV=off`, and empty
  `GOFLAGS` prevent module/toolchain downloads and ambient compiler overlays or
  wrappers. It runs the actual `Adapter.Evaluate` smoke under `strace` and fails
  on any traced socket/network syscall. A source or test inventory change fails
  closed until the isolated file list is reviewed. This is a developer
  diagnostic, not a new `gelt` operator command or trading action.
  It logs a content-free JSON receipt for an accepted mock proposal, rejected
  unknown-settlement and stale-snapshot inputs, retained missing-receipt state
  across close/reopen, durable duplicate-ID rejection, and near-cap denial
  before transport. It cannot activate or submit a proposal.

## Changed files

- `pkg/ai/responses_boundary.go`
- `pkg/ai/responses_boundary_test.go`
- `pkg/ai/decision_grade.go`
- `pkg/ai/evaluation.go`
- `pkg/ai/strict_json.go`
- `pkg/ai/testdata/gelt-ai-evaluation-fixture.v2.json.fixture`
- `pkg/store/sqlite.go`
- `pkg/store/ai_budget.go`
- `pkg/store/ai_budget_test.go`
- `scripts/gelt-ai-budget-smoke`
- `docs/ROADMAP.md`
- `docs/specs/Offline-OpenAI-Advisory-Budget-Boundary.md`

OpenAI's [Spend limits documentation](https://developers.openai.com/api/docs/guides/spend-limits)
says enforcement is not instantaneous and tracked spend can slightly exceed a
configured hard limit. That is why API dispatch stays disabled until a provider
backstop is verified, while the local atomic ledger fails closed at its $90
internal stop.

## Base smoke verification (`bc141d13`)

The base developer-run test entry point passed on Go 1.26.8:

`GOTOOLCHAIN=local GOCACHE=/home/zack/.cache/dev-tmp/gelt-ai-smoke-cache go test -count=1 -p 2 -run '^TestSyntheticBudgetDecisionSmoke$' -v ./pkg/ai`

It emitted `GELT_AI_BUDGET_SMOKE_RECEIPT` with `synthetic_only=true`, an accepted
mock `act`, `Adapter.Evaluate` unknown-settlement and stale-snapshot rejections
before reservation and transport, a retained unknown reservation with zero
usage receipts,
restart totals of 2 microUSD spent and 500000 microUSD reserved, duplicate-ID
rejection after reopen, and near-cap denial before mock transport. No IDs,
evidence text, prompts, or response content are included. The full `pkg/ai` test suite,
focused `pkg/ai` vet, the risk-veto-only synthetic exit regression, and
`git diff --check` also passed on this smoke candidate.
No full race/build, hosted CI, external API/provider client, or broker/order
path was used for the base smoke follow-up.

## Current isolated command verification

`scripts/gelt-ai-budget-smoke` passed on Go 1.26.8. Its receipt records the
same synthetic outcomes above. Its exact non-standard dependency allowlist and
standard network-client package check passed for the selected sources.
`strace -f -e trace=network` observed no socket/network syscalls. The wrapper
requires the system `strace` executable, stops if the `pkg/ai` source or either
test inventory changes, and disables ambient Go environment flags as well as
module/toolchain downloads. A second run with ambient
`GOFLAGS=-toolexec=/nonexistent` and `GOENV=/nonexistent` also passed. It does
not verify the full package suite, product CLI integration,
provider dispatch, account pricing, billing, or the provider hard cap. No
credentials, provider/broker clients, live account data, orders, hosted CI, or
deployment were used.

## Prior adapter verification (base commit `67bcb3c3`)

The base adapter candidate passed, on Go 1.26.8:

- `GOTOOLCHAIN=local GOCACHE=/home/zack/.cache/dev-tmp/gelt-ai-budget-cache go test -count=1 -p 2 ./pkg/ai`.
- `GOTOOLCHAIN=local GOCACHE=/home/zack/.cache/dev-tmp/gelt-ai-budget-cache go test -count=1 -p 2 ./pkg/store -run 'TestAIBudget|TestRecordAIUsage'`.
- `GOTOOLCHAIN=local GOCACHE=/home/zack/.cache/dev-tmp/gelt-ai-budget-cache go test -count=25 -p 2 ./pkg/ai -run '^TestAdapterEvaluateAdmissionIsAtomicAcrossConcurrentInstances$'`.
- `GOTOOLCHAIN=local GOCACHE=/home/zack/.cache/dev-tmp/gelt-ai-budget-cache go vet -p 2 ./pkg/ai` and `git diff --check`.

The adapter cases cover exact model/effort rate-card binding, bounded worst-case
reservation before transport, content-free receipt and actual-cost reconciliation,
request-ID reuse and explicit retries, unknown outcomes with no usage receipt,
manual reconciliation of a missing receipt, near-cap concurrent admissions held
overlapping at the actual mock transport, and UTC month rollover. The repeated
concurrency case passed 25 times. The allocated full-repository race gate
`GOTOOLCHAIN=local GOCACHE=/home/zack/.cache/dev-tmp/gelt-ai-budget-race-cache TMPDIR=/home/zack/.cache/dev-tmp/gelt-ai-budget-race-tmp go test -race -p 2 ./...`
passed with exit 0 across all 32 Go packages on implementation commit
`8c66c1f3deefefe6db3b10113b98cf28162754d6`. That race gate predates the new
smoke test and does not verify it. The separate functional and adversarial
review dispositions for the complete changed-file packet are reported in the
handoff. No provider/API, credential, billing, broker/order, paper action, or
activation was used. Full-repository vet/build and hosted CI have not run for
this local follow-up.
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
requires each explicit retry to reserve separately. Earlier Decision A review
cycles found parser strictness and receipt-accounting issues; those were corrected
with focused regressions. Decision A's functional and adversarial review cycles
also found risk-veto exit-fixture validation,
incomplete-rationale evidence, contradictory typed facts, future-versus-stale
classification, open-position proof for exits, and empty-rationale factuality
and those were each corrected with focused regression coverage. No live API,
broker/provider, credential, order, or hosted CI was used for this delta.

## Remaining gates

The provider hard cap has not been verified, so provider dispatch remains
blocked. Any future API-backed observation mode still requires a provider
transport added through separate reviewed work, independent verification of
the isolated project/key cap, owner authorization, and explicit operational
enablement. This candidate only exercises the sealed offline mock transport;
it does not demonstrate provider reachability, billing, or API behavior. No
paper-action or deployment integration is included.
