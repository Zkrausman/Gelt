---
type: Specification
title: M18 paper-only shadow runner
timestamp: 2026-12-09T00:00:00Z
status: implementation
execution_enabled: explicit-paper-only
---

# Authority and scope

M18 wires the existing M29 enrichment, M30 structure checks, risk gates, and
M13 Part 2 Alpaca paper-order adapter into a bounded command runner. PR #177
(M13 Part 2) is merged on `master`; owner direction authorizes this Tier 2
implementation. Tier 3 live trading remains locked. Verification uses only
synthetic inputs, injected test doubles, and local `httptest` fixtures. No
paper order is placed during implementation, tests, CI, or review. The first
bounded paper roundtrip is explicitly deferred until after this change merges.

# Command behavior

`gelt shadow-runner` defaults to `--dry-run`; `--dry-run` is an equivalent
explicit spelling. It reads bounded caller-supplied option-chain, structure,
and risk-state files, runs M29 enrichment and M30 structure analysis, checks
quote freshness/quality, risk limits, drawdown and daily-loss breakers, and
appends a round-trip-verified observation. Dry-run never reads credentials,
contacts a provider, or submits an order. Supplied market and risk inputs are
labeled unverified.

`--paper --confirm-paper` is required for every paper lifecycle operation. An
order run selects exactly one analyzed structure and caller-supplied quantity
and day-limit price. Before submission it reads a validated ACTIVE USD paper
account, verifies the option entitlement and trading status, lists current
open option orders and reads the complete paper account positions list. It
requires the account to be flat because M18 does not estimate combined risk
from existing holdings. It checks the fresh risk-state snapshot and persistent
runner control state, and applies maximum-open-order, daily-loss, drawdown,
position-risk, stale/crossed-quote, and lockout gates. With a flat account,
position risk is the supplied risk-state amount plus the selected order's
defined maximum loss adjusted for limit-price slippage. Existing positions or
a malformed/unavailable positions snapshot block submission. A selected
structure that fails any gate is journaled and blocked.

The paper client accepts only the exact HTTPS Alpaca paper origin
`https://paper-api.alpaca.markets`, optionally with `/v2` and a trailing slash.
The same normalized endpoint is used for account, positions, and order
requests. Redirects and ambiguous URLs fail closed. Credentials are read only from the three
`APCA_*` environment variables during explicit paper commands; `.env` files
are not loaded and credentials are not included in output or error text.

The runner creates an initial durable equity/session baseline using
`--initialize-paper-state`. The private control journal records account
identity, day-start and high-water equity, breaker/lockout state, and any
unresolved client-order-ID reconciliation. A persistent process lock spans
preflight through result journaling. Paper order journals persist the request
before the one allowed POST. Deterministic client IDs make a retry observe or
reconcile its original intent instead of submitting a second order. An
ambiguous submit is reconciled only through `GetByClientOrderID`; if that
lookup or subsequent status observation is unavailable, the runner preserves
the pending ID and latches a reconciliation lockout.

`--kill-switch` latches the durable halt before listing, canceling, and
reconciling all open option orders. A full 50-order page is drained a page at
a time, up to 100 pages; cancellation is recorded in each per-order journal
and confirmed by status polling plus a final empty open-order list. Breaker
trips use the same bounded cancellation drain. `--clear-kill-switch` requires
no open orders and no pending
reconciliation. A daily/drawdown breaker remains latched until explicit
`--reset-paper-breaker` on a later New York session with no open orders or
pending reconciliation; the new session baseline uses the current paper
account equity. `gelt paper-order` also exposes explicit journaled status,
client-ID reconciliation, and cancellation operations.

# Data and safety limits

Inputs are bounded to 4 MiB chain JSON, 1 MiB structure JSON, and 16 KiB risk
state. The adapter bounds provider bodies and open-order pages, rejects
malformed or unsupported order evidence, and never retries a POST. A full
50-order page is treated as incomplete and blocks a new submission. Paper
receipts retain M13's sanitized request/observation grammar; no synthetic fill,
shadow trade, P&L, or real-account claim is produced. Gelt's explicit paper
order lifecycle commands share the runner's local process lock. The runner
also rereads the account, positions, and open orders before submission and
rechecks the age of all safety inputs immediately before the POST. Activity
created directly at Alpaca after that last snapshot remains outside the local
lock and can race the request; detected changes block the order.

# Changed files

- `pkg/shadow/paper_runner.go`, `pkg/shadow/paper_runner_test.go`: deterministic
  fail-closed candidate gates for limits, quotes, drawdown, and lockout.
- `pkg/shadow/paper_runner_control.go`, `pkg/shadow/paper_runner_control_test.go`,
  `pkg/shadow/lockout.go`: durable control baseline, cross-process runner lock,
  persistent lockout, and safe recovery transitions.
- `pkg/shadow/observation_journal.go`: shared append-and-round-trip observation
  persistence used by M18 and the existing shadow cycle.
- `pkg/broker/paper_order_receipt.go`,
  `pkg/broker/paper_order_receipt_lock_unix.go`,
  `pkg/broker/paper_order_receipt_lock_windows.go`,
  `pkg/broker/alpaca_paper_positions.go`,
  `pkg/broker/alpaca_paper_order_test.go`,
  `pkg/broker/alpaca_paper_positions_test.go`: bounded journal loading,
  compare and replace lifecycle updates, paper account position reads,
  `GetByClientOrderID` reconciliation, status observation, and journaled cancel
  evidence, tested with local HTTPS fixtures.
- `cmd/gelt/shadow_runner.go`, `cmd/gelt/shadow_runner_paper.go`,
  `cmd/gelt/shadow_runner_test.go`, `cmd/gelt/shadow_runner_paper_test.go`:
  CLI parsing, M29/M30 composition, paper preflight, order lifecycle, durable
  state transitions, and mocked runner coverage.
- `cmd/gelt/paper_order.go`, `cmd/gelt/paper_order_test.go`: explicit
  status/reconcile/cancel CLI lifecycle wiring, shared process lock, and
  cancellation terminal-status requirement.
- `cmd/gelt/main.go`, `cmd/gelt/offline_help.go`: command dispatch and help.
- `cmd/gelt/shadow_cycle.go`: shared observation persistence.
- This specification.

# Review remediation dispositions

The first independent review passes identified stale account exposure, missing
durable caller lockout, omitted unfilled-order exposure, incomplete kill-switch
handling for a full provider page, a crash-stranded receipt update lock, a
breaker receipt that could report clear, a CLI/runner submission race, and
risk/quote freshness that could expire before POST. Each was reproduced or
covered by a regression before remediation. M18 now blocks all new entries
when broker positions or open orders exist, durably latches risk lockout,
drains full kill-switch and breaker cancellation pages with a 100-page bound,
continues evaluating daily-loss/drawdown breakers when the order page is full,
and attempts every cancellation in a page before reporting accumulated
cancellation or observation errors. It uses process-released per-order journal
locks, reports the persisted breaker, serializes Gelt paper lifecycle commands
through the runner lock, and rechecks account/position/order snapshots plus
risk, quote, and control freshness immediately before submission. The
standalone paper-order cancel command also fails unless it observes a terminal
order status. New regressions reproduce a full-page automatic breaker drain
and best-effort cancellation when cancel or status polling fails on individual
orders.

# Verification evidence

Base revision: `42c35ad5041f0a02d01eaddad633470df276a38a` (freshly fetched
`origin/master` before implementation).

Implementation code head `21291c281a9dc4e9de990f42eed7ad3a49110bb1` passed
the following local checks against the base above:

- `go test -p 2 -race ./...`
- `go vet -p 2 ./...`
- `go build -p 2 ./...`
- `golangci-lint run --new-from-rev=origin/master --concurrency 2` (0 issues)
- `GOTOOLCHAIN=go1.26.11 GOPROXY=off govulncheck ./...` (0 reachable
  vulnerabilities; 1 imported-package and 43 module advisories were not
  reachable from this code)
- `git diff origin/master...HEAD --check`

Paper API tests use local HTTPS `httptest` fixtures; runner tests use injected
paper-client doubles. The paper-account timeout-body fixture declares a longer
response than its flushed prefix, keeping the response open until timeout so it
tests interruption during body reading rather than a clean empty response. No
`.env` file or real credentials are loaded, and no Alpaca endpoint, account, or
order is contacted by tests or CI. Exact final review-head and hosted CI receipts
are maintained in the pull request and its delivery summary after independent
final reviews complete.

The paper-account timeout fixture follow-up declares a two-byte body and
flushes a one-byte prefix so the client timeout interrupts body reading.
Changed files: `pkg/broker/alpaca_paper_account_test.go` and this specification;
no production broker code changed. Focused verification:
`go test -p 1 ./pkg/broker -run '^TestPaperAccountReaderTimeoutAndCancellation$' -count=10`
(passed). Exact-head and master CI receipts are recorded in the follow-up PR.

# M35 offline synthetic replay

`cmd/gelt/shadow_runner_replay_test.go` adds one deterministic multi-session
replay using the injected in-memory paper-client double and local journals. It
records normal, partial, and rejected receipts; verifies stale and crossed
quotes and a drawdown breach do not submit; confirms the drawdown breaker
persists and drains the mocked open order; checks that UTC midnight alone does
not advance the New York session; then verifies next-session rebaselining,
kill-switch clearing, and a later accepted synthetic lifecycle. Every paper
client call in this replay is served by the test double. It performs no
provider request or real paper order.

The follow-up regression assertions verify that the selected vertical candidate
is rejected specifically for `quote_crossed` with fixture bid greater than ask;
the drawdown path persists an acknowledged `canceled` receipt and leaves no
mocked open orders; and a pre-New-York-date reset rejection leaves the breaker
and lockout latched. The paper-runner fixture injects the in-memory client
factory with synthetic credentials and a deterministic clock.
The companion `TestPaperSessionDateAcrossDSTTransitions` regression verifies
New York calendar dates immediately around spring midnight, the spring-forward
jump, and the repeated fall-back hour.

A further synthetic sequence refreshes the prior-day breaker control with the
mock kill switch at 09:30 New York time, performs a valid but breaker-blocked
evaluation at 09:31, and resets the breaker at 09:32. While the breaker remains
latched, ordinary evaluations preserve the prior `SessionDate` reset boundary.
The explicit reset records the new session date and equity baselines but keeps
the independently latched operator kill switch active. A 09:33 evaluation
remains blocked with no fake submission; only the explicit kill-switch clear at
09:34 permits the later synthetic lifecycle to recover. All client calls use
the in-memory fake; no provider request or real paper order is made.

## Risk-limit equality regression (2026-12-10)

`pkg/shadow/paper_runner_test.go` now locks down the inclusive boundary for
maximum daily loss, drawdown percentage, and projected position risk. A fresh,
valid synthetic state exactly at each configured cap remains within limits;
the existing over-limit cases continue to assert rejection. This records the
gate's strict-`>` comparison semantics without changing runtime behavior.

Focused verification passed:

```text
go test -p 1 ./pkg/shadow -run '^TestEvaluatePaperRunnerGateAllowsExactRiskLimitBoundaries$' -count=1
```

No paper client or order path is exercised.

`PaperRunnerControlState.operator_kill_switch_latched` records the operator
latch separately from the breaker reason. New state writes persist explicit
true or false values. A missing field in legacy schema-v1 state is treated as
unknown; breaker reset preserves that lockout conservatively until an explicit
operator clear. The runner reset test covers that legacy path.

Changed files for this M35 follow-up: `cmd/gelt/shadow_runner_paper.go`,
`cmd/gelt/shadow_runner_paper_test.go`, `cmd/gelt/shadow_runner_replay_test.go`,
`pkg/shadow/lockout.go`, `pkg/shadow/paper_runner_control.go`,
`pkg/shadow/paper_runner_control_test.go`, and this specification. Focused
verification passed:

```text
go test -p 1 ./pkg/shadow -run '^(TestPaperRunnerControlRoundTripAndLockout|TestPaperRunnerControlPreservesOperatorKillSwitchAlongsideBreaker|TestPaperRunnerControlLoadsLegacyOperatorLockout|TestPaperRunnerControlLoadsLegacyBreakerWithUnknownOperatorLatch)$' -count=1
go test -p 1 ./cmd/gelt -run '^(TestShadowRunnerSyntheticMultiSessionReplay|TestShadowRunnerPaperBreakerResetRequiresNextSessionAndNoOrders|TestPaperSessionDateAcrossDSTTransitions)$' -count=1
git diff --check
```

Each focused test command passed, and `git diff --check` passed. Fresh
independent functional and adversarial remediation reviews of commit
`044ad6a` reported no blocker or high findings. Full race, vet, build, lint,
vulnerability, and fuzz checks were not run locally under the lightweight
verification constraint; hosted exact-source CI and final review receipts will
be recorded with the pull request.

## M35 runner freshness boundaries (2026-12-10)

`pkg/shadow/paper_runner_test.go` now fixes the freshness cutoff contract for
the offline paper-runner risk gate: quote and risk-state ages exactly equal to
their configured maxima are accepted, while values one nanosecond older are
rejected with the corresponding reason and gate status. These deterministic
cases exercise the pure `EvaluatePaperRunnerGate` function and do not create a
paper client or invoke an order path.

Changed files: `pkg/shadow/paper_runner_test.go` and this specification.
Focused verification passed:

```text
env TMPDIR=/home/zack/.cache/dev-tmp GOTMPDIR=/home/zack/.cache/dev-tmp go test -p 1 ./pkg/shadow -run '^TestEvaluatePaperRunnerGateAgeBoundaries$' -count=1
ok gelt/pkg/shadow 0.003s
git diff --check
passed
```

Initial packet-only functional and adversarial reviews of the boundary test
and coverage description on base `d28c69b` reported no blocker or high
findings before this closeout evidence was added. The delegated
verification scope permits focused non-race checks only, so no full race,
vet, build, lint, or vulnerability suite was run locally; hosted CI will
provide exact-source delivery gates.
