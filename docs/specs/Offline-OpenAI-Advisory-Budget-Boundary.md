---
title: Offline OpenAI Advisory Boundary and Gross Budget
status: implementation-candidate
created: 2026-12-11
updated: 2026-12-15
---

# Offline OpenAI Advisory Boundary and Gross Budget

## Purpose

Keep the normal advisory adapter offline. The package-private exchange in
`pkg/ai` still has only injected test callers. The synthetic command from
PR #278 uses a disposable ledger and fake exchange. The separate Stage 1
command below owns the persistent campaign and direct Responses transport.
The ordinary build disables provisioning and dispatch. [FLEET-474](FLEET-474.md)
adds a separately built Linux command for one disposable offline preparation
at a fixed private mount. [FLEET-475](FLEET-475.md) added durable bootstrap
checks. [FLEET-477](FLEET-477.md) pins the selected path by SHA-256, UID
and filesystem policy while withholding the host and directory identity.
All builds keep dispatch disabled. None authorizes
production provisioning, credentials, paid calls, shadow runtime, broker
access or orders.

## FLEET-466 Same-month recovery for the shared AI budget (2026-12-14)

This change applies to `pkg/ai.Adapter.Evaluate` and its SQLite `BudgetStore`
on master `a79d3610a1b1b5c6d7ebd876a6564396d33fe1cc`. It supersedes the
same-month restart limitations in the earlier adapter reports below for
processes running this revision against the same database. All transport
tests use injected offline results. The Stage 1 campaign ledger, disposable
mock command and separate JSON shadow capital journal are unchanged.

### Admission and interruption

The existing limit stays at 90,000,000 microUSD per UTC month. Admission
checks monthly totals against settled spend and outstanding holds under the
SQLite writer lock. A missing aggregate with nonzero exposure or a missing
pause row in a populated ledger blocks admission. The prior-month reservation
check still applies. Independent accounting holds remain possible within
the cap.

On upgrade, both `reserved` and `unknown` rows without dispatch metadata
block admission across UTC months. The old adapter could persist only the
`unknown` status after both overrun writes failed. That row cannot prove
it was an ordinary timeout. Migration leaves it held without fabricating a
receipt, latch, pause or retry permission. Only an explicit accounting
`hold` or a committed `retryable` classification distinguishes an ordinary
unknown on this ledger.

Each new reservation has a row in `ai_budget_dispatches`. A partial unique
index permits one `ready` or `consumed` row across the database. Both the
ordinary budget handle and the adapter consult the fence before reserving.

| Phase | Effect on admission and recovery |
| --- | --- |
| `hold` | Accounting only. No transport authority. |
| `ready` | The worst-case hold and owner hash committed together. Only the original caller holds the random nonce. A restart cannot recreate it. |
| `consumed` | A second transaction checked the owner, request ID, UTC month, amount, ledger, pauses and liabilities before consuming the permit once. A crash, lost result or failed liability write keeps the fence. |
| `retryable` | Only the owner can classify an ordinary uncertain response this way. The ID cannot be reused. The full amount stays held, and a distinct ID needs a fresh reservation. |
| `settled` | The reservation, held amount, spend and dispatch phase changed in one transaction. A known overrun also pauses admission. |

The owner hash binds the nonce to the reservation, snapshot version, model
and effort. The adapter checks cancellation and the UTC month again before
calling the injected transport. SQLite holds no transaction over that call.
There is no lease timeout, takeover, automatic retry or refund. An interrupted
pre-wire attempt can strand a full reservation with zero transport calls.
After a classified ordinary transport failure, the accounting write has its
own two-second context. Cancellation during transport therefore does not
discard that classification. A failed commit leaves the permit consumed and
the original amount held. A pause error identifies denied admission without
asserting an overrun or exhausted funds.

### Evidence and competing observers

A validated receipt and the actual amount commit together with a digest
covering the owner hash, reservation ID and month, reserved and actual
amounts, receipt fields and recording time. The digest detects mismatched
local records. It does not authenticate external usage. Amounts returned by
fixtures describe synthetic usage only.

Before reserving, an eligible evaluation may finish an interrupted settlement
from a recorded, within-reservation receipt. The initial read only identifies
a candidate. A write transaction rereads its status, verifies the matching
receipt and budget totals, and settles the original month once. An observer
that replays a completed settlement cannot release a newer reservation.
Recovery never writes an unpause. The existing known-overrun marker path
still records an overrun and permanently pauses admission. A missing receipt
or an unpersisted liability cannot be converted to zero spend. Without
matching evidence the dispatch remains fenced, even when both liability
writes failed and the original amount or reason cannot be recovered.

These guarantees assume the current implementation, an intact SQLite
database shared by the runners and working filesystem locks. They do not
cover independent databases, rollback or replacement of the whole ledger,
privileged edits, mixed-version writers, or external billing. No provider
hard cap, billable token bound, quote entitlement, broker access, orders,
service activation or unattended runtime is established here.

### Changed files and verification

- `pkg/ai/budget_store.go` adds the dispatch state, serializes admission and
  settlement, checks totals and preserves independent holds and pauses.
- `pkg/ai/responses_boundary.go` uses recovery and the one-use permit in the
  existing disabled adapter.
- `pkg/ai/usage_evidence.go` binds completed usage to its reservation and
  verifies that evidence on settlement.
- `pkg/ai/responses_boundary_test.go` adds Linux subprocess barriers, abrupt
  exits, competing admission, interruption, evidence and migration controls.
  The two existing clock fixtures account for the new pre-wire checks.
- `docs/specs/Offline-OpenAI-Advisory-Budget-Boundary.md` records the contract
  and test results.

Before the fix, a fresh request reached transport after an interrupted call,
after both unquantified liability writes failed, and from a stale observer.
The ordinary distinct-ID retry control passed. On the initial tree, the
`TestAIBudgetDispatchPermit`, `TestAIBudgetRestartConsistency`,
`TestAIBudgetSameMonthRecovery` and `TestAIBudgetSameMonthRestart` groups
passed all 34 named cases on Linux with Go 1.26.12. A process-tree
`strace -f -qq -e trace=network` of those groups contained only SIGCHLD and
SIGURG deliveries. Ten race-enabled repetitions of the competing cold
processes test each observed exactly one transport entry, then a blocked
restart. The unchanged `scripts/gelt-ai-budget-smoke` also passed both
network checks. The tests used private synthetic SQLite fixtures and an
isolated network namespace.

### Candidate completion report

Initial functional and adversarial review of tree `54795cd2ea` found no
blocker or high-severity issue. Both reviewers identified that canceling a
request inside the transport could strand a classified ordinary timeout.
The cancellation regression reproduced the failure before the fix. The
revised write uses an independent deadline, and the admission error text
no longer confuses a pending dispatch with exhausted funds.

Fresh functional and adversarial review of the complete revised tree
`7a273a64f5` and its delta found no blocker or high-severity issue.
`TestAIBudgetSameMonthCanceledTransport` now checks both successful
classification and a forced write failure. The five focused groups passed
all 37 named cases with an empty process-tree network trace. The full
`go test -race -p 2 -count=1 ./...` passed all 39 packages, `go vet -p 2 ./...`
passed and patch-scoped golangci-lint v2.15.0 reported zero issues.
Formatting, YAML frontmatter and whitespace checks passed.

Astra blocked the first full candidate `1917548` on the legacy `unknown`
case. A fresh-process regression against that revision reproduced both a
transport entry and an ordinary reservation despite the ambiguous row.
The correction checks the persisted classification in the shared admission
transaction. The regression now requires both denials, unchanged original
exposure and no new reservation, spend, receipt, latch or pause.

Fresh independent functional and adversarial review of the corrected tree
`9c139861e2` found no blocker or high-severity issue. Both legacy states
failed closed, while an explicitly classified timeout still allowed a
separately funded ID. All 38 focused cases passed with an empty process-tree
network trace. The corrected Go source passed all 39 packages under
`go test -race -p 2 -count=1 ./...`, `go vet -p 2 ./...` and patch lint with
zero new findings.

This report records pre-publication verification. The final commit including
this report requires fresh independent and Astra review, the exact-source
Linux checks and hosted CI. No runtime or spending approval follows from
these offline results.

## FLEET-457 Stage 1 Responses connectivity check (2026-12-14)

This implementation candidate starts from merged master
`01c1023124ce8f7ef66ca4f9185b22327d606d29`. Earlier dated delivery notes
below describe their own revisions. No Stage 1 approval carries over from
the synthetic command.

### Command and authority

| Invocation | Result in the ordinary build | Exit |
| --- | --- | --- |
| `gelt-ai-stage1` | Disabled, zero transport attempts, provider hard cap unverified | 0 |
| `gelt-ai-stage1 --check-offline` | FLEET-477 checks the exact request and reports the selected target policy and conditional cost without reading the host or ledger | 0 on success |
| `gelt-ai-stage1 --prepare-ledger` | No preparation target in this build | 2 |
| `gelt-ai-stage1 --provider-smoke` | Missing reviewed dispatch authority | 2 |
| Combined, repeated or unrecognized arguments | Fixed usage text without echoing input | 2 |

Only a reviewed source change can supply the actual Linux directory and
installation pins for provisioning. That operation requires empty dispatch authority. It creates
the directory's `stage1` child and database exclusively and returns a digest
binding a random ledger nonce to the location, device and inode identities.
A separate dispatch release must pin that digest. Ordinary opens use SQLite
`mode=rw` and never initialize, migrate or replace state. Missing, empty,
linked, insecure, mismatched or inconsistent state blocks dispatch.

The command accepts no override for project, key, host, transport, budget,
time, ledger, prompt or request. A disabled call returns before opening the
ledger or reading `OPENAI_API_KEY`. In an authorized release, recovery runs
before credential lookup. The credential must match the reviewed digest.
The only destination is `POST https://api.openai.com/v1/responses`.
The fresh direct HTTP/1.1 transport disables proxies, reuse, replay and
automatic decompression. There is one `RoundTrip` with a 30-second deadline,
no redirect following, retry, tool, alternate model or fallback. The response
body limit is 64 KiB. Attempt counts measure local transport calls.
An HTTP 101 response is closed without reading the upgraded stream.
Any declared content encoding, including an empty or repeated field, a
content-encoding trailer or automatic decompression, prevents settlement.
The cap verification flag describes approval at admission for that attempt.
Denial and recovery without a new attempt always report it as false.

### Exposure and recovery

The exact 485-byte body has SHA-256
`11a773891d1e117edce0554dbd7242abf3029797256c70fa9b420e710da89fa5`.
It fixes `gpt-6.2-sol`, low reasoning effort, default service tier, no tools,
`store: false`, one campaign identifier and a strict JSON connectivity
response. No market data, grader labels or user text enter the request.

The provisional `2026-12-14/sol-short/v1` card uses 33 and 66 micro-USD per
input and output token respectively. Its assumptions are $5 and $10 per
million, a 6× multiplier, 10% uplift and no cache discount. See the
[model reference](https://developers.openai.com/api/docs/models/gpt-6.2-sol)
and [pricing reference](https://developers.openai.com/api/docs/pricing).
Checked integer arithmetic gives `50,000 × 33 + 4,096 × 66 = 1,920,336`
micro-USD. The entire $2 campaign is reserved. The byte limit and this
calculation establish neither the actual input count nor a billed ceiling.
The offline check reports those assumptions and the required hold. It performs
no reservation. Admission also requires independently reviewed input, price
and aggregate exposure evidence bound to the release, ledger and UTC window.
All persisted amounts describe conservative exposure. No invoice amount is
inferred from token usage.

[FLEET-483](FLEET-483.md) validates disjoint cache reads and writes and
the optional retention split. All input retains the maximum short-context
rate. A response outside that pricing band cannot settle at that rate.

1. A single-connection SQLite ledger uses immediate write transactions and
   full synchronization. Admission includes unsettled holds, larger observed
   liabilities and settled exposure. The new hold must fit the persistent $2
   campaign, the $90 UTC-month gross stop including prior local exposure,
   and the approved total of at most $100 including other gross exposure.
   Both the baseline and outside-writer exclusion require independent evidence.
2. Admission commits the hold and a unique owner generation together. A
   second transaction checks the exact owner, month, authorization, request,
   price version, amount, remaining time and both pause flags. It consumes
   the permit once and exclusively creates and syncs `stage1.attempted` in
   the parent before committing. Restoring an earlier database alone cannot
   reopen the campaign. Simultaneous rollback of all trusted local state or
   modification by a privileged actor requires independent external controls.
3. The runner rechecks the time window and cancellation before transport.
   No cold process inherits a permit. A crash before dispatch can strand a
   full hold. Lost responses, rejected or partial messages, invalid usage and
   failed writes never refund it. If even the unknown-state update fails,
   the durable consumed permit remains unavailable. There is no reset or
   timeout release. Ordinary distinct-ID retries in `pkg/ai` remain unchanged.
4. A valid input or output total outside signed 64-bit range or an
   uncomputable exposure latches an unquantified pause with a fixed reason
   and no invented amount. An invalid cache detail prevents settlement
   while preserving the hold and any clear overrun. Quantifiable overages
   latch the liability pause even on rejected complete responses. An
   unrelated invalid field can disqualify completion while leaving the model
   and two usage counts unambiguous. A duplicate or case alias of any of
   those accounting fields invalidates that evidence. Unknown
   outcomes retain the larger of the original hold and any observed overage.
5. A completed, matching response records the response-ID digest, usage,
   exposure and an integrity digest binding the ledger, release and owner.
   Reconciliation rechecks the receipt and recomputes exposure before
   replacing the hold atomically. A crash between those commits is recoverable
   without another attempt. The digest detects mismatched records and confers
   no provider authentication. Recovery never clears an independent operator
   pause or a liability pause. Broker lockouts and risk controls are untouched.

### Activation prerequisites

The [FLEET-474 offline build](FLEET-474.md) can produce only disposable
verification evidence. Never use that mount, nonce or digest for a dispatch
release. [FLEET-475](FLEET-475.md) checks the bootstrap sync sequence
on disposable state. [FLEET-477](FLEET-477.md) commits to the selected
absolute path, UID 1000 and local ext4 separately from the paper runner.
The parent must be established and verified before a reviewed source
change can supply its identity. Actual provisioning requires separate
authorization, exclusive custody and an independently verified receipt. A subsequent
dispatch release must independently pin that persistent identity and pass
the gates below. FLEET-458 remains owner-only.

Keep dispatch disabled. Before any authenticated preflight, obtain Zack's
explicit scope for the isolated project, read-only checks and credential
source. Separately verify the model and tier, applicable rates and surcharges,
the complete billable input bound including schema, metadata and provider
framing, and the 4,096-token output limit including reasoning. Verify existing
gross spend, pending liabilities, key isolation and exclusion of competing
writers throughout the approved UTC window. The
[provider spend-limit guidance](https://developers.openai.com/api/docs/guides/spend-limits)
describes possible enforcement lag. A configured limit or budget alert alone
cannot establish a $100 hard stop. Require independent evidence covering that
lag and the full aggregate ceiling. Without it, the gate stays closed.

Keep `OPENAI_API_KEY` unset for this ticket. Any future authorization
release must continue to isolate ordinary tests and CI from real dispatch.
Provisioning and a single paid smoke require separately reviewed releases,
exact-source checks and explicit owner authorization for the pinned ledger,
request, window and maximum exposure. This candidate provides no external
cap proof, credential validation, TLS exchange, quote entitlements, paper
execution, unattended supervisor or kill-switch acceptance. Tier 3 stays locked.

### Candidate completion report

| Changed files | Responsibility |
| --- | --- |
| `cmd/gelt-ai-stage1/main.go` and `main_test.go` | Fixed entrypoint, signal cancellation and sanitized exits |
| `internal/aistage1/provider_request.go` and `provider_runner.go` | Reviewed authority, request, arithmetic, dispatch and recovery |
| `internal/aistage1/responses_transport.go` and `evidence.go` | Direct transport and strict completion and usage parsing |
| `internal/aistage1/ledger_files.go` and `store.go` | Exclusive provisioning, identity, reservation, fencing and settlement |
| `internal/aistage1/stage1_test.go`, `recovery_test.go` and `responses_transport_test.go` | Denial, accounting, process interruption, contention and HTTP framing |
| `docs/specs/Offline-OpenAI-Advisory-Budget-Boundary.md` | Scope, operational prerequisites and verification evidence |

Preliminary adversarial review found automatic ledger recreation, missing
overflow classification and ambiguous cost labels. The candidate separates
bootstrap from dispatch, pins ledger identity, records unquantified pauses
and names observed and settled exposure explicitly. Self-review reproduced
cross-ledger receipt substitution and cancellation during the final clock
check. The regressions pass after binding the receipt to release scope and
checking cancellation last.

Functional and adversarial review of the first local patch at `ed5d40eb41`
both identified a high-severity case where a mixed-case metadata key hid
valid overage evidence. Functional review also found that an unfinished
reasoning item could settle and an upgraded HTTP stream could block a read.
All three regressions failed before remediation. The decoder now tracks
strict completion separately from unambiguous accounting fields, checks
any reported reasoning status, and the transport promptly closes a 101.
The original 39-package race and standard test runs, vet, build, patch lint
and cached vulnerability scan passed on the earlier snapshot. Those results
do not qualify a changed head.

The designated Astra reviewer cleared the disabled scope of the next local
patch at `f5875e38d9`. Both fresh local reviews confirmed the earlier fixes
and found no blocker or high issue. Both flagged contradictory content
encoding headers. One also flagged stale cap reporting after approval expiry.
The regressions reproduced premature settlement and a misleading success
flag on zero-attempt outcomes. The revised transport rejects encoded
responses while preserving unambiguous overage evidence. The runner sets
the cap flag only on an admitted attempt. This revision requires fresh
review and exact-source verification.

Focused Linux checks used Go 1.26.12, an isolated home and network namespace,
disabled module downloads and at most two build workers. Both packages passed
`go test -count=1 -p 2 -parallel 1 -v` (173 named tests and subtests),
`go test -race -count=1 -p 2 -parallel 1`, `go vet -p 2` and
`golangci-lint run --concurrency 2` (v2.15.0, zero findings). The command
passed `go build -p 2`. Its dependency closure contains only the command and
`internal/aistage1` from Gelt. The unchanged `scripts/gelt-ai-budget-smoke`
passed its ordinary retry and network-denial checks.

Network-only `strace -f -q -e trace=network -e signal=none` on the four command
cases above showed only process exits. Seventeen controlled HTTP scenarios
each transmitted one complete request through the production HTTP transport
over `net.Pipe` in place of a TLS stream. Fresh test processes covered competing
owners, pre-wire interruption, missing outcomes, failed writes, UTC rollover,
ledger loss, receipt substitution and concurrent recovery. All responses
and approvals in those tests were synthetic. Full delivery gates, final
independent and adversarial review and exact-source CI remain separate from
these focused results.

## Mock Responses transport and usage liability slice (2026-12-14)

- Added a package-private Responses HTTP adapter for the fixed API endpoint. It
  requires an injected `http.RoundTripper`, constructs no default client,
  follows no redirects, retries nothing, and reads no environment or key. The
  only tests and examples in this slice inject fake RoundTrippers.
- The request builder puts the versioned rate-card `max_output_tokens` on the
  wire, so the pre-dispatch reservation covers that requested output maximum.
  Request validation requires an explicit JSON boolean `store: false`; an
  omitted or true value is rejected before transport.
- The HTTP mock adapter computes reported input/output usage cost independently
  of proposal decoding and rate-card token maxima. When the reported model and
  integer usage counts are usable, an over-reservation amount remains
  available to the budget adapter even if proposal JSON is invalid or the
  bounded body has a rejected status, media type, or response envelope. The
  unsafe proposal is withheld, the known amount is recorded and reconciled,
  and later admission remains paused after reopening the ledger.
- Both reported token-count fields are validated before an out-of-range count
  is classified as unquantifiable. A valid integer outside signed `int64`
  returns `errResponsesUsageTokenUnrepresentable`; two valid in-range counts
  whose computed gross cost exceeds signed `int64` return
  `errResponsesUsageCostUncomputable`. Either classification preserves the
  existing reservation as `unknown` and held, with no actual cost, spend,
  receipt, known-overrun latch, or proposal fabricated. A reservation-keyed
  latch stores only the fixed reason code, UTC month, and reserved amount, and
  durable admission stays paused across UTC months and fresh processes.
- Missing, quoted, malformed, fractional/exponent, and otherwise unavailable
  usage remain ordinary unknown reservations without the unquantified latch or
  durable pause. Arbitrary transport failures also remain ordinary unknown
  outcomes. If the primary reservation-latch transaction fails, fallback first
  attempts to commit a durable global admission pause using one fresh two-second
  context independent of request cancellation. It marks the reservation unknown
  only after that pause commit succeeds. If the process stops after the pause
  commit but before the later status write, a cold process sees the pause before
  migration or admission; it creates no January ledger row and dispatches no
  fake request. If both the primary reservation-latch transaction and fallback
  pause write fail, the later fallback status write is skipped, the original
  reservation remains `reserved`, the database-keyed in-process guard blocks
  other handles in that process, and the returned error states restart
  protection is unproven. No automatic settlement or release mechanism is
  added.
- When the primary reservation-latch transaction and fallback pause both fail,
  a fresh process can still encounter the original prior-month reservation in
  `reserved` state with no persisted pause or usage evidence. Before
  initializing the current month's ledger row,
  admission now checks for any reservation from an earlier UTC month that
  remains `reserved`. A match returns the existing paused-admission error and
  rolls back without creating a current-month row or dispatching. The check
  does not change the old reservation, infer spend or actual cost, create a
  receipt or latch, or set or clear the persisted operator pause. It is
  deliberately conservative for every prior-month `reserved` row because the
  row does not record whether dispatch began; admission stays quarantined until
  the reservation leaves `reserved` through an existing lifecycle path.
  Settled and ordinary `unknown` rows retain their previous admission behavior.
  This check protects a later UTC month only; if both fallback writes fail,
  same-month restart protection remains unproven. Same-month recovery and
  competing-process admission/dispatch fencing remain explicit pre-activation
  blockers. No automatic recovery or operator-pause clearing is added.
- Focused regressions distinguish ordinary gross-cap exhaustion from a durable
  pause, require one fake attempt, reject retries before transport, exercise
  reservation identity/idempotence and conflicting persisted fields, verify
  primary-write fallback, interruption between fallback writes, canceled
  request context, and failed fallback-pause behavior, and check fresh January
  admission against a read-only pre-migration inspection of the validated
  SQLite fixture. For dual persistence failure, the cold child proves that the
  `reserved` December row blocks January before dispatch and without a January
  row, fabricated spend, actual cost, receipt, latch, or persisted pause.
  Controls prove settled and ordinary `unknown` December rows retain admission
  behavior, a valid receipt plus reconciliation removes the derived quarantine,
  and reconciliation does not clear a separately persisted operator pause.
  Mixed oversized plus missing/quoted/malformed counts remain ordinary unknown
  outcomes.
- This slice does not add a CLI or wire the HTTP adapter to the real provider
  path. The compile-time provider-cap gate remains false. The existing
  `pkg/ai.Router`, `pkg/ai.NewRouter`, and `pkg/ai.AIResponse` API and the
  orchestrator caller remain unchanged. The standalone command is deferred
  because moving the legacy Router to make the command broker-free would break
  those exported paths; no one-shot or paid command is claimed. This local
  unquantified-liability latch does not verify the external `$100/month`
  provider cap and does not enable dispatch.

Changed files in this slice:

- `pkg/ai/budget_store.go`
- `pkg/ai/budget_store_test.go`
- `pkg/ai/responses_boundary.go`
- `pkg/ai/responses_boundary_test.go`
- `pkg/ai/responses_http_transport.go`
- `pkg/ai/responses_http_transport_test.go`
- `docs/specs/Offline-OpenAI-Advisory-Budget-Boundary.md`

Focused offline verification on local Go 1.26.8. The branch started from
approved master `e62faa93e6037a509cc9775c2816ef6aacf61f86`; while the work was
in progress, master advanced through two unrelated test-only commits to
`b15258ec4feef1fac9ac77728488ef90ef3f8268` (hosted push run `49313008152`
passed). The branch was ordinarily rebased onto that exact master; neither
intervening commit changed any of the seven approved paths.

- Before the production fix, `env GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off GOENV=off GOFLAGS= go test -count=1 -p 1 -parallel 1 ./pkg/ai -run '^TestReportedUsageCostOverflowHasDistinctClassification$' -v` exited 1: mixed oversized and missing/quoted counts were classified as token-count overflow before the opposite count was validated.
- After the fix, the same focused parser command passed. `env GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off GOENV=off GOFLAGS= go test -count=1 -p 1 -parallel 1 ./pkg/ai -run '^TestAdapterEvaluateRetainsUnknownOutcomeAndRequiresNewRetryID$' -v` passed, including fresh-process January denial, identity conflicts, durable fallback pause, and simultaneous persistence failure. The selected HTTP/parser command `env GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off GOENV=off GOFLAGS= go test -count=1 -p 1 -parallel 1 ./pkg/ai -run '^(TestHTTPMockDistinguishesMissingUsageFromTransportFailure|TestReportedUsageCostOverflowHasDistinctClassification|TestBudgetAdmissionDistinguishesOrdinaryExhaustionFromPause|TestHTTPMockPreservesUsageOnRejectedHTTPStatus)$' -v` passed.
- `env GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off GOENV=off GOFLAGS= scripts/gelt-ai-budget-smoke` passed both pinned source lanes and reported that the legacy and fake HTTP network traces were empty. The earlier historical `1 unclassified` smoke receipts remain unresolved; this later clean receipt is not a diagnosis of those failures.
- Initial draft head `38058e55e164affc0bcbf5c56db8a30dd7fbb0f5` hosted run `49314380141` stopped at lint before tests: gosec G101 treated the fixed reason string `token_count_unrepresentable` as a possible credential. The corrected reason is `usage_count_out_of_range`; no lint suppression was added. Prior head `b809cdeb6f78bf172e45a302098217965e397f44` hosted CI run `49314935594` passed but Astra blocked its fallback write order and missing pre-migration state check; corrected-head CI remains pending.
- `git diff --check` passed. Full package/race/vet/build checks were not run locally; exact-head hosted CI and independent review are still required.

## Astra fallback repair verification (2026-12-14)

- Initial reruns exposed two mismatches between test request IDs and the fixed child-fixture reservation ID. Both fixtures were corrected to use the fixed identity; no production change was needed for those test failures.
- After the final fallback-order change, focused verification on the corrected source tree used Go 1.26.8: `env GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off GOENV=off GOFLAGS= go test -count=1 -p 1 -parallel 1 ./pkg/ai -run '^(TestAdapterEvaluateRetainsUnknownOutcomeAndRequiresNewRetryID|TestHTTPMockDistinguishesMissingUsageFromTransportFailure|TestReportedUsageCostOverflowHasDistinctClassification|TestBudgetAdmissionDistinguishesOrdinaryExhaustionFromPause)$' -v` passed. It includes the interrupted-between-writes child, canceled-request fallback, and process-only hold when the fallback pause fails.
- The exact pre-quarantine head `35534f156b9934b2001f4c23267bde5c104fb1d4` passed hosted CI run `49318343880`; Astra review blocked that head on dual-persistence-failure restart admission. Its first strict smoke attempt did not certify: `env GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off GOENV=off GOFLAGS= scripts/gelt-ai-budget-smoke` rejected one sanitized trace event in the legacy lane (`status_source=strace`, `exit_status=0`, `trace_state=nonempty`, `unclassified_shape_other_lt32 1`). The script stopped before reporting the fake HTTP lane. A separate later invocation on a clean isolated checkout of the same exact head passed both lanes and found empty network traces. That pass establishes only no recurrence; it does not diagnose the earlier failure or certify a later candidate. No trace allowlist was changed. No full local race suite was run.

## Prior-month reserved cold-start quarantine (2026-12-14)

- This candidate is a successor on branch `codex/gelt-unquantified-liability-20261214`,
  based on exact PR head `35534f156b9934b2001f4c23267bde5c104fb1d4` and target
  master `b15258ec4feef1fac9ac77728488ef90ef3f8268`. It changes only
  `pkg/ai/budget_store.go`, `pkg/ai/budget_store_test.go`,
  `pkg/ai/responses_boundary_test.go`, and this specification. At the time this
  verification entry was drafted, the new head had not yet been published for
  hosted CI or fresh exact-diff Astra review.
- The dual-persistence-failure path has a separate-process January regression.
  The child reads the synthetic SQLite fixture through a validated read-only
  URI before constructing `BudgetStore`, confirms December remains `reserved`
  with no actual cost, spend, receipt, latch, January row, or durable pause,
  then attempts one fixed January admission. Admission is denied before the
  injected mock transport and leaves no January ledger rows. The test is
  coupled to the actual case where the latch and fallback-pause writes both
  fail, rather than only seeding an unrelated reservation.
- Controls passed for an old settled row and an ordinary old `unknown` row; a
  valid persisted usage receipt plus reconciliation removes the derived
  reservation quarantine. A separate regression confirms that settlement does
  not clear a durable operator pause.
- The existing duplicate-ID UTC-rollover test now proves both sides of the
  boundary: a January request is quarantined while December remains reserved;
  after persisting and reconciling a synthetic December receipt, the same ID is
  still rejected, while a distinct January ID can reserve the full fresh-month
  cap.
- `TestAIBudgetUsesUTCMonthAndRetriesReserveSeparately` now explicitly settles
  its December reservations before asserting the new UTC month has a fresh
  cap. The first run of the exact package command below exited 1 at that test
  because the fixture left December `reserved`; after both rollover tests were
  updated, the complete package suite passed with that command.
- Focused verification on local Go 1.26.8 used
  `env GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off GOENV=off GOFLAGS= go test -count=1 -p 1 -parallel 1 ./pkg/ai -run '^TestAdapterEvaluateRetainsUnknownOutcomeAndRequiresNewRetryID$' -v`
  and passed. The selected offline parser/accounting regressions
  `env GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off GOENV=off GOFLAGS= go test -count=1 -p 1 -parallel 1 ./pkg/ai -run '^(TestHTTPMockDistinguishesMissingUsageFromTransportFailure|TestReportedUsageCostOverflowHasDistinctClassification|TestBudgetAdmissionDistinguishesOrdinaryExhaustionFromPause|TestHTTPMockPreservesUsageOnRejectedHTTPStatus)$' -v`
  also passed. `gofmt` passed. These are focused checks; no full/race suite was
  run locally.
- The full offline single-package suite passed on the candidate working tree:
  `env GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off GOENV=off go test -count=1 -p 1 -parallel 1 ./pkg/ai`
  (`ok gelt/pkg/ai 0.293s`). `git diff --check` passed after the final test
  edits. No full/race/repository-wide suite was run.
- A strict smoke result must be bound separately to the final pinned candidate
  head. The earlier `35534f1` pass is not a substitute, and the original
  `unclassified_shape_other_lt32 1` failure remains unexplained; no cause is
  inferred from the later clean run.

No provider call, key access, broker call, order, paid API, service activation,
or deployment occurred.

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
  requires a durable `BudgetStore`, an explicit request ID, and a versioned rate card
  bound to the exact pinned model and effort. It computes the conservative
  maximum input-plus-output cost and atomically reserves that amount against the
  fixed $90/month UTC gross cap before calling the sealed in-package mock
  transport. It writes a content-free token/latency receipt and reconciles the
  mock's actual gross cost against the reservation. A transport error or
  malformed/untrusted response without a known overrun leaves the full
  reservation in place and marks it `unknown` when that state update succeeds.
  If the transport reports a nonnegative known actual gross cost above its
  reservation, including alongside a transport error, the adapter latches
  local admission closed and stores the known actual amount on the unresolved
  reservation before reconciliation. It applies the same rule when proposal
  decoding fails. Admissions
  check this liability across UTC months and process restarts. Successful
  reconciliation records the actual amount and durably pauses future admission,
  even when token counts exceed rate-card bounds or a detailed usage-receipt
  write fails. If settlement fails but the liability marker can be written, the
  original hold and known actual remain recorded and all later admissions stay
  paused until explicit reconciliation. If storage also rejects the marker,
  reopened handles in the current process remain paused; the error states that a
  process restart cannot be guaranteed to stay blocked because no durable pause
  was saved. Those safety paths return no proposal and do not invent a receipt or
  cost estimate. A receipt failure without a known overrun remains unknown with
  the reservation held. Request-ID reuse cannot dispatch again, and every
  explicit retry requires a separate reservation.
  There is no provider transport implementation or user-configurable transport
  hook, and API dispatch remains disabled.
- `Adapter.Evaluate` applies `CheckInputEligibility` before request construction,
  using the reservation time. Ineligible snapshots return `ErrUnsafeProposal`
  before request construction, budget reservation, or mock transport, except
  when risk veto is the sole failed act-entry input gate. That exception
  preserves a possible synthetic exit. After decoding and accounting for a
  completed response, the adapter applies `GradeOffline` again at decision
  time; it withholds proposals that fail the deterministic safety gate or
  make scored unsupported rationale claims while retaining the usage receipt
  and reconciliation. A factually supported `skip` remains available even
  when it does not match the synthetic expected-action label. `GradeOffline`
  rejects `act` under a risk veto and permits `exit` only with matching
  evidence for an open synthetic position.
- The AI `BudgetStore` type and constructor are exported from `pkg/ai` for
  opening and closing the ledger; its mutation methods remain package-private.
  It persists conservative gross reservations in integer microUSD under a
  fixed $90/month UTC calendar cap. Reservation
  admission is atomic across independent `BudgetStore` instances, and receipt
  insertion is unique per reservation.
  Retries use distinct IDs;
  unknown outcomes retain reservations until known actual usage is persisted
  and explicitly reconciled. The
  adapter-level tests hold an in-flight reservation open while a second
  independent `BudgetStore` instance attempts admission near the cap, proving rejected
  work cannot reach the mock transport. Explicit reconciliation can account for
  only an actual amount persisted with a completed usage receipt or a known
  overrun marker. An amount alone cannot clear a missing or untrusted usage hold;
  no operator-supplied recovery evidence format is implemented. No current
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
  `GOPROXY=off`, `GOSUMDB=off`, `GOTOOLCHAIN=local`, `GOENV=off`, empty
  `GOFLAGS`, and `GOMAXPROCS=1` prevent module/toolchain downloads and ambient
  compiler overlays or wrappers while bounding the Go subprocess. It runs the
  actual `Adapter.Evaluate` smoke under `strace` and fails
  on any traced socket/network syscall. A source or test inventory change fails
  closed until the isolated file list is reviewed. This is a developer
  diagnostic, not a new `gelt` operator command or trading action.
  It logs a content-free JSON receipt for an accepted mock proposal, rejected
  unknown-settlement and stale-snapshot inputs, retained missing-receipt state
  across close/reopen, durable duplicate-ID rejection, and near-cap denial
  before transport. It cannot activate or submit a proposal.

## Changed files

- `pkg/ai/budget_store.go`
- `pkg/ai/budget_store_test.go`
- `pkg/ai/responses_boundary.go`
- `pkg/ai/responses_boundary_test.go`
- `pkg/ai/usage_evidence.go`
- `pkg/ai/decision_grade.go`
- `pkg/ai/evaluation.go`
- `pkg/ai/decision_input_timestamp_test.go`
- `pkg/ai/strict_json.go`
- `pkg/ai/testdata/decision-input-timestamp-recreated.v1.json.fixture`
- `pkg/ai/testdata/gelt-ai-evaluation-fixture.v2.json.fixture`
- `pkg/store/sqlite.go`
- `pkg/store/store_public_api_test.go`
- `pkg/portfolio/rebalancer_test.go`
- `pkg/robinhood/sandbox_test.go`
- `pkg/ai/unsettled_known_overrun_test.go`
- `scripts/gelt-ai-budget-smoke`
- `docs/ROADMAP.md`
- `docs/specs/Offline-OpenAI-Advisory-Budget-Boundary.md`

OpenAI's [Spend limits documentation](https://developers.openai.com/api/docs/guides/spend-limits)
says enforcement is not instantaneous and tracked spend can slightly exceed a
configured hard limit. That is why API dispatch stays disabled until a provider
backstop is verified, while the local atomic ledger fails closed at its $90
internal stop.

## Known-overrun double-failure follow-up (earlier shared-Store candidate)

When receipt insertion and transactional settlement both fail after a valid
mock response reports an actual amount above its reservation, the adapter now
latches admission closed, records the known amount on the unresolved hold when
SQLite permits, and returns no proposal. Reservation checks reject that marker
independently of UTC month. If the marker write also fails, the in-process
guard still blocks reopened handles for that database path and the returned
error explicitly says persistence across a process restart is not guaranteed.

Focused verification on the current-master PR candidate ran on Go 1.26.8,
with module resolution disabled and an isolated network namespace:

- `go test -p 1 -parallel 1 -count=1 ./pkg/ai -run '^(TestUnsettledKnownOverrunBlocksAdmissionAcrossUTCMonthReopen|TestUnpersistedKnownOverrunBlocksReopenedStoreInProcess)$' -v` passed both regressions.
- `go test -p 1 -parallel 1 -count=1 ./pkg/store ./pkg/ai -run '^(TestAIBudget.*|TestRecordAIUsage.*|TestAdapterEvaluate.*|TestAdapterKnownOverrunBeyondRateCardBoundsPausesAdmission|TestAdapterReceiptWriteFailureDoesNotBypassKnownOverrunPause|TestUnsettledKnownOverrunBlocksAdmissionAcrossUTCMonthReopen|TestUnpersistedKnownOverrunBlocksReopenedStoreInProcess)$' -v` passed the budget, retry, rollover, concurrent-admission, adapter, and new double-failure cases.
- `scripts/gelt-ai-budget-smoke` passed. It ran the synthetic acceptance smoke and both regressions; its `strace` network check found no network syscalls. The script's source and dependency inventories passed.
- `git diff --check` passed. No full suite, race build, provider, broker, account, or paid call was used.

The first hosted `build-and-test` run on PR head `e22a184c32b01e191a092c3e3e4c509edb8b4ace` reported staticcheck `QF1003` in the freshness-claim grader. The grader now uses a tagged switch and rejects an unrecognized freshness value by default. After this correction, the full `pkg/ai` test package and `go vet -p 2 ./pkg/ai` passed with module downloads disabled. The local `golangci-lint` binary is unavailable; the corrected exact-head hosted run is the lint verification.

## Reconciliation evidence correction (earlier shared-Store candidate)

Reconciliation now requires the exact actual amount already persisted with a
completed usage receipt, or on the known-overrun liability marker. In the
earlier shared-Store candidate, the ordinary receipt and reservation amount
were committed together by a Store transaction after post-decode adapter
validation. That transition was later found mintable through public module
APIs; the package-private ownership correction below supersedes this design.
An unknown transport outcome with no persisted actual amount rejects
caller-supplied amounts and newly supplied receipts, including zero; its original
hold remains across reopen. Only a completed receipt already persisted before
the unknown transition, or a known-overrun marker, can authorize settlement. The overrun
marker path still lets the adapter retain a known amount when detailed receipt
insertion fails, while a failed marker write prevents settlement and reports
that a later process restart cannot be guaranteed to remain blocked.

The regression was first reproduced on the prior candidate: reconciling an
unknown reservation with actual zero returned success, stored zero as actual,
and released the hold. After correction, these focused checks passed with module
resolution disabled:

- `go test -p 2 -parallel 2 -count=1 ./pkg/store ./pkg/ai` passed both packages.
- `go vet -p 2 ./pkg/store ./pkg/ai` passed.
- `scripts/gelt-ai-budget-smoke` passed its mock receipt and known-overrun cases;
  `strace` observed no socket/network syscalls.
- `git diff --check` passed. No repository-wide race/build/fuzz suite or actual
  provider, account, broker, or order action was run.

## Package-private budget ownership correction (current PR candidate)

The AI budget ledger now lives in `pkg/ai` beside `Adapter.Evaluate`. Its
reservation, unknown-state, overrun, reconciliation, and receipt-write methods
are unexported to other Go packages. Exported `NewBudgetStore` returns a handle
with only `Close`; the general `pkg/store.Store` no longer creates these AI
tables or exposes a writable database handle. The mock transport interface and
adapter constructor are both unexported, so external packages cannot inject a
custom `RoundTrip` implementation. This keeps
completed-response persistence within the package that decodes and validates
the response, without an exported evidence constructor or writer.

On the pinned local candidate, this focused package command passed:

`GOPROXY=off GOSUMDB=off GOENV=off GOTOOLCHAIN=local TMPDIR=/home/zack/.cache/dev-tmp/gelt-ai-budget-pr-tmp GOCACHE=/home/zack/.cache/dev-tmp/gelt-ai-budget-pr-cache go test -p 2 -parallel 2 -count=1 ./pkg/ai ./pkg/store ./pkg/portfolio ./pkg/robinhood`

The same environment with `go vet -p 2 ./pkg/ai ./pkg/store ./pkg/portfolio ./pkg/robinhood` passed. Focused adapter tests for risk-vetoed act rejection, mismatched-exit rejection, truthful discretionary abstention, and decision-time freshness passed:

`GOPROXY=off GOSUMDB=off GOENV=off GOTOOLCHAIN=local TMPDIR=/home/zack/.cache/dev-tmp/gelt-ai-budget-pr-tmp GOCACHE=/home/zack/.cache/dev-tmp/gelt-ai-budget-pr-cache go test -p 1 -parallel 1 -count=1 ./pkg/ai -run '^(TestAdapterEvaluateAllowsSyntheticExitWhenRiskVetoIsTheOnlyInputVeto|TestAdapterEvaluateWithholdsUnsafeProposalAfterReconcilingUsage|TestAdapterEvaluateAllowsTruthfulDiscretionaryAbstention|TestAdapterEvaluateRechecksFreshnessAtDecisionTime|TestAdapterMalformedResponseKnownOverrunPausesAdmission|TestAdapterTransportErrorKnownOverrunPausesAdmission)$' -v`

The known-overrun regressions cover actual cost beyond the reservation despite
out-of-card token counts, malformed proposal decoding, or a transport error.
Each withholds a proposal, records the known actual cost, and prevents
follow-up transport on the same or reopened store. Successful reconciliation
marks the reservation settled and pauses admission. Their focused command passed
offline with `-p 1`; the guarded smoke above also exercises the malformed and
transport-error cases under its network syscall trace.

`TMPDIR=/home/zack/.cache/dev-tmp/gelt-ai-budget-pr-tmp GOCACHE=/home/zack/.cache/dev-tmp/gelt-ai-budget-pr-cache scripts/gelt-ai-budget-smoke` passed its exact source/dependency inventory and synthetic `Adapter.Evaluate` receipt; `strace` observed no network syscalls. `git diff --check` passed. The full race suite, repository-wide vet/build/lint, and hosted exact-head CI have not run on this local candidate. No provider-side cap, account, paper order, or live operation was tested.

An external-module compile probe that attempted to embed `ai.MockTransport`
and reference `ai.NewMockAdapter` failed with the expected undefined-symbol
errors after both declarations were made package-private.

## Independent runtime acceptance gates

The December 31 acceptance target is an unattended 24/7 paper-only shadow
runtime. This offline boundary can be reviewed and delivered independently, but
does not qualify that runtime. Provider dispatch remains compile-time disabled.
Before that separate runtime acceptance, the exact reviewed Linux
head still needs serialized `-p 2` repository gates, verified provider-side
gross cap at or below $100/month with the internal $90/month stop, and restart
and reconciliation checks. Real-quote no-order shadow evidence is still needed
for options candidates V/L/C during supported options sessions and BTC/ETH
spot observations around the clock. The runtime also needs an independently
tested kill switch and lockout, plus evidence that Tier 3/live execution remains
inaccessible. These are separate reviewed slices; this PR neither enables paid
dispatch nor deploys or activates a runner.

## Independently reviewable runtime increments

[FLEET-459](FLEET-459.md) implements the one-shot market-data reader for
increment 3. Basic option quotes remain indicative diagnostics. The reader
cannot authorize an order, run a strategy, dispatch a model request or
qualify the supervisor. Its local tests leave provider acceptance open.

1. **This PR:** close the local budget and settlement failure paths while keeping
   provider dispatch disabled. It can ship after independent source review and
   exact-head Linux CI; it is not the provider hard-cap proof.
2. **Durable operations guards:** verify restart/reconciliation against the
   persistent ledger, then separately test kill-switch lockout and that Tier 3
   endpoints/actions cannot be selected. Keep each guard change narrowly scoped
   and inactive by default.
3. **No-order observation inputs:** qualify source identity, rights, per-leg
   quote timestamps and session/calendar eligibility. Add independent
   observation receipts for V, L and C one candidate at a time, then BTC and
   ETH spot separately. These record would-act/skip evidence only and never
   submit orders.
4. **24/7 supervisor:** after the quote and guard slices pass their own review,
   add the around-the-clock process lifecycle and prove restart, lockout,
   supported options-session behavior, and continuous BTC/ETH observation.
5. **Paid API prerequisite:** independently verify an isolated provider limit
   of at most $100 gross per UTC month and the local $90 fail-closed reserve
   across concurrency, restart and reconciliation. Only a separate owner-
   approved change may introduce API dispatch; no result in this candidate
   qualifies that change.

Each successor needs its own focused tests, independent review, exact-source
Linux gates and CI. Passing one increment does not qualify or activate the
unattended runtime.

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

## Synthetic campaign smoke prep (December 14, 2026)

The isolated `scripts/gelt-ai-budget-smoke` test inventory now includes
`decision_input_timestamp_test.go` and requires its recreated timestamp fixture
to exist. Its explicit test source list includes that test file, and its
selector names the current `TestUnpersistedKnownOverrunBlocksColdProcess`
regression. The wrapper captures verbose test output and fails if any expected
test does not emit a test-run marker. One explicit command-line source/test
file list feeds both dependency checks and `go test`; `go list -deps -test`
includes test-only imports in the exact non-standard dependency allowlist and
standard network-client package check. The wrapper retains disabled
module/toolchain downloads and the `strace` socket/network syscall check.

The added test-only synthetic campaign seeds $88 of settled mock ledger usage,
then exercises an exact $2 reservation against the existing fixed $90 local
monthly gross cap. It verifies that the $2 reservation is present before the
single mock dispatch, that settlement reaches the $90 local limit, and that a
subsequent request is rejected without another dispatch. A paired missing-usage
case verifies that the $2 reservation remains unknown, no usage receipt or
proposal is produced, and only one mock call occurs. The selected existing
`TestAdapterEvaluateRetainsUnknownOutcomeAndRequiresNewRetryID` regression also
verifies that an ambiguous transport result returns no proposal and rejects
same-ID retry without another mock call. The sanitized campaign receipt is
emitted only after both new subtests pass and labels its allowance as test-only;
it states that neither a separate product $2 guard nor the provider hard cap
has been verified.

Changed files in this follow-up:

- `scripts/gelt-ai-budget-smoke`
- `pkg/ai/responses_boundary_test.go`
- `docs/specs/Offline-OpenAI-Advisory-Budget-Boundary.md`

Focused verification on the working tree based on `c2caabc10dcef076b55497f8442f5dcea3399bca` used Go 1.26.8:

- `gofmt -w pkg/ai/responses_boundary_test.go` completed.
- `sh -n scripts/gelt-ai-budget-smoke` passed.
- `git diff --check` passed.
- `scripts/gelt-ai-budget-smoke` passed the selected synthetic smoke, campaign,
  unknown-outcome retry, known-overrun, cold-process, and timestamp-recreation tests. All eight
  expected test names were observed in verbose output, the exact dependency and
  test inventories passed, and `strace` observed no socket/network syscalls.
- No full-package or repository-wide race suite, CI workflow, provider call,
  paid call, account access, order action, service activation, or deployment was
  run. This synthetic campaign does not establish a separate $2 product guard,
  provider $100 hard-cap enforcement, or real billing behavior.

## Exact-head trace incident (December 14, 2026)

The first invocation of `scripts/gelt-ai-budget-smoke` on committed head
`72fb5f2f634de35f57d3a9c2b57c0f691a71e5d5` ran all selected tests successfully,
then rejected its receipt because the network trace file was nonempty. The
script's exit trap deleted that file before its syscall contents or provenance
could be recorded. That exact head is not certified as a clean no-network run.
Earlier working-tree passes and later reruns on that same head do not erase this
failure and are not used as certification evidence.

The wrapper classifies a nonempty trace before cleanup using only syscall names
and counts; trace arguments and payloads are never printed. It strips both
bracketed and bare numeric PID prefixes, including padded PID fields. Any
nonempty trace still rejects the smoke. A nonzero `strace` exit, missing or
unreadable trace file, or `strace:` collection diagnostic also rejects the
smoke. The trace check runs before expected-test marker validation, and test
receipt lines are suppressed on every failure path. HUP, INT, and TERM exit
with nonzero signal status, classify any available trace, and then clean up.

An inline synthetic classifier self-check covers a leading-space numeric PID,
a padded bracketed PID, and an unclassified line. It requires exact syscall
name/count output, so synthetic arguments and the payload marker cannot appear
in diagnostics.

The diagnostic-enhanced commit
`666b7dfba692c6adb6707f88d361aa84b1591ce6` was then checked on Go 1.26.8
linux/amd64. `sh -n scripts/gelt-ai-budget-smoke` and
`git diff --check c2caabc10dcef076b55497f8442f5dcea3399bca...HEAD` passed.
The exact-head `scripts/gelt-ai-budget-smoke` invocation exited 0; all eight
expected tests ran, the completed strace trace was empty, and no socket/network
syscalls were observed. This result is separate from the rejected `72fb5f2`
invocation; it does not retroactively certify that earlier head. Hosted PR CI
for `666b7df` was still in progress when this result was recorded. No full
repository race/vet suite was run locally.

## Trace completeness follow-up (December 14, 2026)

The first focused rerun after the initial trace-classifier change rejected a
nonempty trace and reported one `unclassified` record. The raw trace was not
printed and cleanup removed it, so its provenance remains unavailable. The
wrapper was then hardened to strip leading whitespace and padded PID fields in
addition to bare numeric and `[pid N]` prefixes. This earlier rejection remains
recorded as a rejected run and is not certified or erased by the later pass.

The corrected wrapper removes its pre-created trace path immediately before
invoking `strace`, then requires the resulting path to exist as a readable
regular file. A successful child cannot be treated as a clean trace if `strace`
failed to create its output. A nonzero `strace` status, a `strace:` collection
diagnostic, any nonempty trace, or a signal rejects before test receipts are
emitted. Trace classification precedes test-marker checks; the full trace
remains available until those checks complete, then the exit trap cleans the
private temporary files.

The two synthetic campaign database opens now use the existing validated
safe-URI fixture helper with `rwc` mode. Focused failure-path probes used only
fixed local fake `strace` fixtures: zero-exit fakes that produced no trace file
or a non-file trace path were rejected with status 1 and no receipt/success
text; a zero-exit fake with a `strace:` collection warning was rejected with
status 1; a TERM fake was rejected with status 143 and its generated temporary
files were removed; and a nonzero fake containing one synthetic bare-PID
`connect` record was rejected with status 1 while printing only `1 connect`.
These fake-tool checks do not constitute a real trace pass.

After the PID-prefix correction, the focused wrapper entrypoint was rerun on
commit `b1bcfc969b55478afe6e0771025163f0a8dbd272` and passed: all eight
expected tests ran, the completed trace was empty, and no socket/network
syscalls were observed. `sh -n scripts/gelt-ai-budget-smoke` and
`git diff --check` passed. This result is distinct from both rejected trace
runs above. No full local race/vet suite or provider, broker, account, paid,
order, service, or deployment action was used.

## Known-overrun follow-up (local successor)

On December 12, 2026, focused synthetic `Adapter.Evaluate` regressions verified
that a valid mock completion with 120 microUSD actual cost against a 119
microUSD reservation now records the actual amount and durably pauses
admission when its input token count exceeds the rate-card bound by one. The
same invariant is covered when insertion of the detailed usage receipt fails:
the overrun is still reconciled, the receipt storage error remains visible,
and no proposal is returned. Both cases deny a second evaluation before the
mock transport; the rate-bound case also denies after closing and reopening
the SQLite store. Tests verify that no detailed receipt is fabricated. The
unchanged transport-unknown test still confirms that missing/untrusted usage
retains the reservation as unknown. The focused command was:

`GOPROXY=off GOSUMDB=off go test -p 2 ./pkg/ai -run '^(TestAdapterKnownOverrunBeyondRateCardBoundsPausesAdmission|TestAdapterReceiptWriteFailureDoesNotBypassKnownOverrunPause|TestAdapterEvaluateRetainsUnknownOutcomeAndRequiresNewRetryID|TestAdapterEvaluateReservesWorstCaseAndPersistsReceiptAndReconciliation)$' -count=1 -v`

It passed on the local successor. This does not verify the complete package or
repository gates, provider pricing/caps, credentials, billing, or any runtime
provider path.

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

## Fresh decision-timestamp fixture recreation (2026-12-13)

Added a newly authored, sanitized, synthetic timestamp fixture for the offline
input-eligibility gate. Its fixed `decision_at` is `2026-12-13T14:00:00Z`;
snapshot metadata is fixed at `2026-12-13T13:55:00Z` and required evidence at
`2026-12-13T13:50:00Z`, with a 600-second maximum age. The regression requires
the corrected timestamp to pass at the exact evidence age boundary. A decision
timestamp one second later
specifically makes required evidence stale and must fail closed. Removing
`decision_at` leaves it absent, and the zero evaluation time must be rejected
as invalid input. The test does not
consult the wall clock or call a provider, broker, account, or order path.

The fixture is a fresh recreation and is not claimed to match or reproduce any
historical grader packet. The historical v2 packet digest
`96ebf07288e95d01e871d7b46cd1a80ca4e9b034f38d0f74cd592fdc587d7b10` is retained
only as provenance; this change does not replay it or infer equivalence. The
previous v1 report remains 7 pass and 1 held because the held case lacked a
frozen evaluator timestamp.

Verification on the staged source:

- `GOTOOLCHAIN=go1.26.12 go test -p 2 ./pkg/ai -run '^TestDecisionInputTimestampRecreationFailsClosedWithoutCorrectClock$' -count=1` passed.
- The single serialized repository-wide race suite,
  `GOTOOLCHAIN=go1.26.1 go test -race -p 2 ./...`, passed. It was not repeated
  after confirming the workflow's Go 1.26.12 pin, preserving the one-heavy-suite
  slot; exact-source hosted CI remains pending.
- `GOTOOLCHAIN=go1.26.12 go vet -p 2 ./...` and
  `GOTOOLCHAIN=go1.26.12 go build -p 2 ./...` passed.
- Pinned `govulncheck` v1.10.0 in default text mode reported no vulnerabilities
  with Go 1.26.12. Earlier scans with Go 1.26.1 and 1.26.11 reported standard
  library findings fixed by the workflow-pinned Go 1.26.12.
- Pinned `golangci-lint` v2.15.0 with
  `--concurrency 2 --new-from-rev=HEAD` reported 0 patch findings. The
  unscoped full-repository run reported 79 existing findings (19 `errcheck`,
  25 `exhaustive`, 35 `gosec`) outside this patch.

## Aggregate admission and B03 settled fresh-process control (2026-12-13)

The offline mock ledger continues to enforce a fixed local gross ceiling of
90,000,000 micro-USD per UTC month. Reservation admission now checks nonnegative
spent and held values against the remaining cap using subtraction bounds before
adding a reservation, avoiding an overflowing aggregate sum. This is an
internal mock-ledger guard and does not verify a provider-side cap.

The B08 synthetic boundary tests seed settled December spend of 89,999,880
micro-USD and a maximum reservation of 120 micro-USD. Exact fit is admitted
once; the mock reports 80 micro-USD and the reservation settles. A subsequent
120 micro-USD attempt is denied before a second mock dispatch. Repeating from
89,999,881 spent is denied before transport. A third case starts at 89,999,880
spent with 1 micro-USD already held; the 120 micro-USD attempt is rejected,
leaves the existing hold intact, and produces no mock call. Each rejection
in the adapter boundary test asserts the ledger is not paused and has no
overrun latch, so a pause cannot masquerade as cap enforcement.

The B03 control settles a December synthetic request in child process A. A
fresh child process B opens the same validated SQLite fixture after the UTC
month rollover, admits one distinct January request and settles it. Each child
makes exactly one mock call. Both months finish with 80 micro-USD spent, zero
held, two receipts total, no pause, and no overrun latch. Reuse of the settled
December ID is denied without dispatch. Only the parent creates the fixture;
the parent and both children use read-only state checks before child writes,
validated SQLite URI modes, fixed child test selection, and two fixed scenarios.

This delta covers B03 and the local B08 aggregate boundary only. It does not
verify the external $100/month provider hard cap, any provider or project-level
liability, missing/wrong/empty ledger rejection before migration (B06), or the
remaining cold-recovery and aggregate vectors. Provider dispatch remains
disabled. No provider/API call, credential use, paid spend, broker/order action,
deployment, or service activation was used.

### Candidate evidence

The code-only candidate at `fb67315c947b703cc36d42aaaffeb9ada624e3e1` is based
on exact green master `68b5a4626ee32b208526c1afec7a7a2e745d8727`. On Linux with
Go 1.26.8, the focused command passed:

`go test -p 1 -parallel 1 -count=1 ./pkg/ai -run '^(TestAIBudgetAggregateAdmissionAtExactCapAndOneMicroOver|TestAdapterAggregateCapAllowsExactFitThenRejectsWithoutDispatch|TestAIBudgetSettledAcrossFreshProcessB03|TestAIBudgetSettledFreshProcessB03Child)$' -v`

The changed code files are `pkg/ai/budget_store.go`,
`pkg/ai/budget_store_test.go`, and `pkg/ai/responses_boundary_test.go`. This
specification is the only documentation file in the cap change. The independent
code-only adversarial review at `fb67315c947b703cc36d42aaaffeb9ada624e3e1`
was CLEAN. The specification-inclusive final review and hosted CI for the draft
PR remain pending. No repository-wide or full-package local suite was run for
this delta.

## HTTP usage overflow and fake-transport trace correction (December 14, 2026)

This correction is a direct successor to held mock-only candidate
`9eb428b520744119cfdb041e7945f54bd8dccdc0`.

Changed files in this correction:

- `pkg/ai/responses_http_transport.go`
- `pkg/ai/responses_http_transport_test.go`
- `scripts/gelt-ai-budget-smoke`
- `docs/specs/Offline-OpenAI-Advisory-Budget-Boundary.md`

- HTTP usage token counts outside signed `int64` now return the distinct
  `errResponsesUsageTokenUnrepresentable` classification. Missing or malformed
  usage remains `errResponsesUsageUnavailable`. Reported cost uses arbitrary
  precision intermediate multiplication and ceiling division, then checks the
  final amount against `int64`. Therefore `MaxInt64` tokens at one microUSD per
  token remain representable, while actual final-cost overflow retains the
  `errResponsesUsageCostUncomputable` classification.
- The five HTTP test fixture sites flagged in review now use the existing
  validated SQLite URI helpers. The overrun case explicitly creates with
  `rwc` and reopens with `rw`.
- The smoke script separately pins the legacy no-network source graph and the
  focused fake HTTP transport graph, checks exact dependencies and expected
  test starts, and applies the strict syscall trace gate to both. Any network
  syscall or incomplete trace still rejects the run; unknown trace content is
  not accepted and no trace allowlist was broadened.
- The earlier `1 unclassified` invocation remains a failed historical result.
  Its raw trace was not retained, so its cause remains unverified. The fresh
  corrected entrypoint run below does not explain or retroactively certify that
  earlier invocation.

Focused verification on Go 1.26.8 linux/amd64:

- `sh -n scripts/gelt-ai-budget-smoke` — passed.
- `git diff --check` — passed.
- `env GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off GOENV=off scripts/gelt-ai-budget-smoke` — passed. The legacy synthetic tests and the exact fake HTTP tests both executed under `strace -f -qq -e trace=network -e signal=none`; the completed traces were empty and the script emitted the final receipt only after checking every expected test marker.
- From `pkg/ai`, `env GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off GOENV=off GOFLAGS= GOMAXPROCS=1 go test -count=1 -p 1 -parallel 1 -run '^(TestResponsesHTTPTransportUsesOnlyInjectedFixedEndpointOnce|TestResponsesHTTPTransportRejectsUnboundedRequestBeforeRoundTrip|TestResponsesHTTPTransportRequiresExplicitStoreFalse|TestAdapterWireOutputLimitMatchesWorstCaseReservation|TestHTTPMockPreservesReportedOverrunWhenProposalIsInvalidAcrossReopen|TestHTTPMockDistinguishesMissingUsageFromTransportFailure|TestHTTPMockPreservesUsageOnRejectedHTTPStatus|TestReportedUsageCostOverflowHasDistinctClassification|TestBudgetAdmissionDistinguishesOrdinaryExhaustionFromPause|TestResponsesHTTPTransportRejectsAmbiguousAndOversizedOutcomes|TestResponsesTransportConstructorAndProviderGateFailClosed)$' budget_store.go decision_grade.go evaluation.go responses_boundary.go responses_http_transport.go strict_json.go usage_evidence.go budget_store_test.go responses_boundary_test.go responses_http_transport_test.go unsettled_known_overrun_test.go` — passed (`ok command-line-arguments 0.023s`). Its cost table covers representable `MaxInt64` cost, genuine final overflow, out-of-range token count, and missing usage.
- `env GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off GOENV=off GOFLAGS= GOMAXPROCS=1 go vet -p 1 ./pkg/ai` — passed.

These are offline mock results only. External provider hard-cap enforcement,
the product-specific campaign guard, paid-call behavior, and a durable latch
for unquantified usage remain unverified. The unquantified-liability case
remains a provider-activation blocker. No key, provider, broker, order, paid
call, service, or deployment path was exercised.

## Post-review parser and inventory fail-closed correction (December 14, 2026)

The independent read-only review of `21ead3ee8c49b75675547aa14c3b57aa3923a8ef`
identified two issues. First, unmarshalling into `json.Number` alone accepts a
quoted numeric string. The usage parser now requires a JSON number token before
range parsing; focused cases for quoted input and quoted output token values
require the unavailable-usage classification. Adapter-level fake transport
cases also prove each quoted count is rejected after one attempt, returns no
proposal, leaves the reservation unknown with no actual amount or usage receipt,
keeps the full reservation held, and does not set the durable pause or overrun
latch. Second, POSIX pipeline status could hide a failed `go list` if it emitted
rows before failing. The legacy and HTTP source-graph inventory commands now
capture `go list` directly and reject its nonzero exit before sorting or
filtering results.

After these corrections, the same focused explicit-file `pkg/ai` test command
documented above passed, including both quoted-token cases. The same smoke
entrypoint passed again with the expected test markers and empty traces in both
lanes; `go vet -p 1 ./pkg/ai`, `sh -n scripts/gelt-ai-budget-smoke`, and
`git diff --check` also passed. A temporary fake `go` wrapper ran the real
`go list`, emitted its dependency rows, and then returned status 73; the smoke
script rejected it with status 2 and no test receipt. These are local focused
checks only. At submission of the cumulative draft against current master,
exact-head hosted CI and fresh independent review were pending. No merge or
provider activation is authorized.

## Preserve usage when only body close fails (December 14, 2026)

The independent review of cumulative head
`f7453e33dd8d9c2cf4e774759150af31eec52545` found that a close-only failure after
a complete bounded read discarded the body before usage accounting. The HTTP
transport now rejects that response while returning its fully read bounded
body to the mock adapter. The new fake adapter regression reports 201 microUSD
against a 101 microUSD reservation and verifies one fake attempt, no proposal,
the persisted actual overrun and admission pause, plus rejection after
reopening the safe SQLite fixture.

This corrects only the close-only failure case; read failures and oversized or
empty bodies still return no body for accounting. The earlier hosted CI run
`49262277101` was green on the preceding head, so it does not cover this change.
On local Go 1.26.8, the focused close-failure command from `pkg/ai` passed:

`env GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off GOENV=off GOFLAGS= GOMAXPROCS=1 go test -count=1 -p 1 -parallel 1 -run '^TestHTTPMockPreservesReportedOverrunWhenBodyCloseFailsAcrossReopen$' budget_store.go decision_grade.go evaluation.go responses_boundary.go responses_http_transport.go strict_json.go usage_evidence.go budget_store_test.go responses_boundary_test.go responses_http_transport_test.go unsettled_known_overrun_test.go`

- The broader focused `pkg/ai` explicit-file test selection passed.
- `env GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off GOENV=off GOFLAGS= GOMAXPROCS=1 go vet -p 1 ./pkg/ai` passed.
- `env GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off GOENV=off scripts/gelt-ai-budget-smoke` passed both lanes; both network traces were empty.
- `sh -n scripts/gelt-ai-budget-smoke` and `git diff --check` passed.

The corrected successor requires fresh exact-head hosted CI and independent
review before any merge. No provider activation is authorized.

## Serialized full Linux verification (2026-12-14)

The following verification was run on implementation commit
`46f12fbb2277fa7960631bcfd07ae2573bb81221`, based on
`b15258ec4feef1fac9ac77728488ef90ef3f8268`. The Go commands used Go 1.26.12
and ran one at a time with `-p 2`, a sanitized empty environment, isolated
`HOME`, cached dependencies, and a network namespace with no routes. No
credentials, provider or broker access, orders, paid calls, or service
activation were available.

- `go test -race -p 2 ./...` passed across the repository.
- `go vet -p 2 ./...` and `go build -p 2 ./...` passed.
- The CI-matching risk fuzz selection,
  `go test -p 2 -run='^$' -fuzz=FuzzPortfolioRiskDescriptiveLimits -fuzztime=3s -parallel=2 ./pkg/risk`,
  passed with 49,085 executions.
- Pinned golangci-lint v2.15.0's patch gate,
  `golangci-lint run --concurrency 2 --new-from-rev=origin/master ./...`,
  passed with zero new issues. The unrestricted local run reported 79 total
  repository findings; it did not determine the patch-gate result.
- Pinned govulncheck v1.10.0 text mode,
  `govulncheck -db file:///home/zack/.cache/dev-tmp/gelt277-vulndb-20261214/db ./...`,
  reported no vulnerabilities using the official static Go database snapshot.
  The ZIP SHA-256 is
  `67c6de7baab4bbcd65ab825ad0d10bb57ad2e7cca45fa7219fb84b42f568aae2`; its
  `index/db.json` reports `modified: 2026-12-11T21:51:05Z`. The database paths,
  member types, size bounds, and CRCs were validated before extraction.
- `git diff --check origin/master...HEAD` passed and the implementation
  worktree was clean at that head.

The exact-head strict smoke pass is separately recorded by Astra on
`46f12fbb2277fa7960631bcfd07ae2573bb81221`; both original mock lanes had empty
network traces. The earlier rejected invocation remains preserved and
unexplained. The temporary observer's detailed counters were discarded. No
smoke rerun was performed for this verification entry.

This verification entry is a documentation-only closeout after implementation
commit `46f12fbb2277fa7960631bcfd07ae2573bb81221`; its new commit must receive
fresh independent and distinct adversarial review, followed by exact-head
verification under the ticket-delivery gate. The external `$100/month` provider
cap, same-month dual-write recovery, and competing-process admission/dispatch
fencing remain unverified or explicit pre-activation blockers. The PR remains
a draft; no provider path was enabled.

## Standalone synthetic $2 campaign smoke (2026-12-14)

This follow-up adds a deterministic mock-only command at
`cmd/gelt-ai-smoke` backed by `internal/aismoke`. It is a local contract
harness, not a provider command and not an adapter for the existing `pkg/ai`
orchestrator. It has no provider constructor, endpoint selection, credential
lookup, broker import, decision output, or real transport. It accepts no
arguments and emits one sanitized JSON receipt after all assertions pass.

The isolated ledger enforces a fixed $2 synthetic campaign ceiling separately
from its fixed $90 synthetic UTC-month ceiling. A reservation is committed
before the injected fake exchange runs. The command reserves and settles an
exact $2 campaign amount while monthly usage remains far below $90, then
proves another request is rejected before its fake exchange is called. The
synthetic Responses fixture uses one micro-USD per token only to exercise
integer accounting; it is not an OpenAI rate card or cost estimate.

An incomplete response with `incomplete_details.reason=max_output_tokens` and
valid positive usage is classified as pending. The reservation remains held;
the command returns no proposal, does not reconcile the known usage, and does
not retry. A paired completed response settles known usage and releases its
hold. Missing, malformed, or overflowing usage and transport errors remain
pending with the reservation held. Transport and response-parsing errors
return only the generic `ErrReconciliationPending` sentinel, never raw error
details. Valid but incomplete evidence, including absent or null usage, returns
a pending disposition with no error; callers must inspect the disposition.
Tests compare the exact sentinel identity so wrapped errors cannot add private
detail. Reusing a reservation ID is rejected before the fake exchange.
Receipts omit response bodies, token counts, endpoint data, credentials, and
reservation IDs.

The first independent and adversarial exact-diff reviews found two high issues
on commit `550f904`: filesystem paths containing `?` could be parsed as
SQLite DSN options, and duplicate or case-variant JSON fields could override
larger usage counts.
`OpenStore` now accepts a filesystem path, resolves it to an absolute path,
and constructs a `file:` URI with path escaping and fixed `mode=rwc`. The
Responses parser scans JSON objects before struct decoding, rejects duplicate
keys and noncanonical case variants of accounting fields, and leaves an
ambiguous response pending. Regression tests preserve a valid sibling SQLite
sentinel when the requested parent contains `?`, and prove ambiguous usage
does not release the reservation. A monthly-cap denial control also proves
the campaign reservation rolls back when the separate monthly guard rejects.

Fresh review of successor `7b9dd44` found that the sentinel fixture itself
used a raw SQLite path. It now opens that fixture through the same escaped URI
helper. The command also asserts its fake exchange was called exactly once,
and a completed status paired with a nonempty incomplete reason remains
pending with its reservation held.

Fresh functional and adversarial review of `625dab7` found that unsupported
`usage.total_tokens` and top-level `error` fields could be ignored, and that a
supplied `incomplete_details` object with a null or missing reason was
indistinguishable from no incomplete details. The bounded synthetic decoder
now rejects unknown envelope, usage, and incomplete-detail fields. It records
whether a non-null incomplete-details object was supplied, so even an empty
object or null reason keeps completed status pending. Regressions prove one
fake dispatch, no proposal or fabricated spend, and both campaign and monthly
holds remain intact; a null `incomplete_details` value still matches the
completed paired control. The command's snapshot reads campaign and monthly
balances separately and is not qualified for concurrent runners.

The synthetic balances count settled usage plus the original outstanding
reservations. If reported usage exceeds its reservation, the runner leaves
that original hold pending but does not add the excess to the ledger or set an
overrun pause. The command therefore is not a gross cap under unexpected
overrun; any broader or paid use requires separate fail-closed overrun
liability handling.

The adversarial follow-up also suggested a distinct-ID admission assertion
while a prior reservation is still held. The incomplete-usage regression now
checks campaign and monthly holds before fake dispatch, denies a new ID whose
reservation would exceed remaining campaign capacity, and proves the denial
does not change either ledger balance or invoke the second fake exchange.

Changed files in this increment:

- `internal/aismoke/budget_store.go`
- `internal/aismoke/budget_store_test.go`
- `internal/aismoke/responses.go`
- `internal/aismoke/responses_test.go`
- `internal/aismoke/runner.go`
- `internal/aismoke/runner_test.go`
- `cmd/gelt-ai-smoke/main.go`
- `cmd/gelt-ai-smoke/main_test.go`
- `docs/specs/Offline-OpenAI-Advisory-Budget-Boundary.md`

Final local verification used Go 1.26.8 with module and toolchain downloads
disabled on head `20dac88293e7515c5081ee3155cd1eb584568d3b`, based on
`a85747f5abeea3a58089ef608c1a70acda6d51b6`. Repository CI is pinned to Go
1.26.12. The complete review packet SHA-256 is
`32e5fe290443f53fbd250dd4557775264ba9688f9f5006ece85fc3ce9fa8e555`.

Fresh functional review of the complete diff and latest remediation delta was
CLEAN with no blocker/high finding on that exact head. A distinct fresh
adversarial review was also CLEAN with no blocker/high finding. The optional
adversarial suggestion to test a distinct-ID admission while an earlier hold
is outstanding was accepted and is covered by the latest head. At code head
`20dac88`, hosted CI and PR publication had not run. After that head was
reviewed, draft PR #278 was opened on `cc3676202ccd16bec5c1dbba475adb148f913b1f`;
run `49372904913` was in progress on that earlier code head.

- `env GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off GOENV=off go test -count=1 -p 1 -parallel 1 ./internal/aismoke ./cmd/gelt-ai-smoke` passed.
- `env GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off GOENV=off go vet -p 1 ./internal/aismoke ./cmd/gelt-ai-smoke` passed.
- `env GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off GOENV=off go build -p 1 -o /tmp/gelt-ai-smoke-625dab7.GvXKr0/gelt-ai-smoke ./cmd/gelt-ai-smoke` exited 0.
- `strace -f -qq -e trace=network /tmp/gelt-ai-smoke-625dab7.GvXKr0/gelt-ai-smoke` exited 0 and emitted the sanitized receipt summarized below. It printed one Go runtime `SIGURG`; no network syscall was present.
- Dependency closure contains no Gelt broker, Robinhood, strategies, `pkg/ai`, or `net/http` package. It does contain standard `net`, `net/url`, and `os/exec` through SQLite; the trace establishes only that this command path made no network syscall.
- YAML frontmatter parsing with `yaml.safe_load` and `git diff --check a85747f5abeea3a58089ef608c1a70acda6d51b6...HEAD` passed.

The receipt labels the scenario `mock_only_synthetic` and
`provider_hard_cap_verified=false`. It does not prove a $2 limit on the
existing Gelt adapter, an external $100/month provider cap, or any provider
behavior. The command creates a disposable per-invocation database, so it does
not enforce a campaign budget across separate command executions. Same-month
cross-process dispatch fencing, crash-safe dispatch ownership, and durable
reconciliation remain pre-activation blockers; this mock-only command is not
Stage 1 qualified. No full-repository race, vet, build, lint, or vulnerability
suite was run because this increment was explicitly limited to focused offline
verification. The first hosted run on code head `8b4d87c`
(`49374316365`) failed at lint before later checks: two G304 findings came
from sentinel reads via a variable path, and two `nilerr` findings came from
silently returning nil for transport or parse errors while retaining the
reservation. The sentinel test now reads through a scoped `os.Root`, and the
runner returns the generic pending-reconciliation sentinel instead of nil.
`golangci-lint` is not installed locally. Draft PR #278 was opened on reviewed code head
`cc3676202ccd16bec5c1dbba475adb148f913b1f` against the same base. Its hosted
run `49372904913` was in progress when this status note was written. This
historical status entry was added by documentation-only commit `fbd578c`.
Later commits `8b4d87c`, `3511c6f`, and `5818b2b` advanced the PR branch with
the overrun disclosure and lint/redaction fixes. Hosted run `49377003855` then
passed on reviewed code head `b3d531ff3a43104a58c8bc4fcac77fb118b8a014`,
including lint, reachable-vulnerability, build, test, bounded-fuzz, and vet
steps. The PR remains a draft and unmerged. This specification update is
documentation-only; its pushed head still requires exact hosted CI before any
merge. No merge has occurred.
