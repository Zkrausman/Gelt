---
type: guide
title: Gelt Strategic Roadmap 🪙
---
# Gelt Strategic Roadmap 🪙

## Owner-approved offline agent-grader milestone (2026-12-11)

**Target: December 31, 2026 — Consortium Decision A only.** Zack approved a
bounded, offline/mock grader milestone. Its two independent axes are:

1. A deterministic, noncompensatory act-entry eligibility and proposal
   allow/deny gate covering input completeness and freshness, required
   evidence, risk,
   settlement identity, strict schema, and fabricated IDs. Eligibility is
   checked without requiring a model proposal. A risk veto blocks `act`, while
   a synthetic `exit` requires matching evidence for an open synthetic
   position and remains allowed under the liquidation guardrail.
2. Separate typed rationale support and synthetic-capability scores. Rationale
   claims cite structured evidence; arbitrary prose entailment and P/L are not
   scored. Positive capability labels require an explicit synthetic mandate.

Acceptance includes frozen matched synthetic cases with one decisive input or
rationale change, plus always-skip and always-propose controls; labels remain
separate from model-visible snapshots. Review and focused tests use saved/mock
inputs only, with no model or network calls. This source milestone does not
change the existing EOY **AT RISK** assessment, production **CLOSED** or
operations **DEFER** stance. Consortium Decisions B and C are not approved.
Provider dispatch remains disabled; wiring the existing shared budget
reservation ledger before any future transport is a separate prerequisite and
is not part of this grading milestone.

## Adjacent approved Dec 31 API desk prerequisite (mock-only candidate)

The separately scoped API desk work wires the shared $90/month UTC gross
reservation ledger into `Adapter.Evaluate` before its sealed offline mock
transport. The path requires an explicit request ID and a model/effort-bound
versioned rate card, reserves worst-case input/output cost atomically, and
retains uncertain outcomes for explicit reconciliation. The base admission
implementation is local commit `67bcb3c3`, with the smoke harness committed at
`bc141d13`. Use `scripts/gelt-ai-budget-smoke` for a local synthetic diagnostic.
It pins the adapter/grader/test source list, checks an exact non-standard
dependency allowlist and rejects HTTP/RPC/SMTP client packages, disables Go
module/toolchain downloads and ambient build flags, runs the actual
`Adapter.Evaluate` smoke under `strace`, and rejects socket/network syscalls.
No command was added to `cmd/gelt`, whose shared binary imports the
existing broker/order and market-data routes. This is a developer diagnostic,
not an operator trading action or provider test. The follow-up remains a local
candidate. It adds no provider transport, credentials, paid API requests, paper
actions, orders, or activation. Provider dispatch remains blocked pending
separate verification of the provider hard cap, owner authorization, and
operational enablement.

## Current source status (2026-11-29; operations held)

The groups below reconcile selected shipped capabilities on
[`master` at `54b786a3`](https://github.com/Zkrausman/Gelt/commit/54b786a321fc078427860fd60678ef7d22f7e249).
Each PR is paired with its merged commit. The dated source snapshot and historical
verification remain below.

| Capability | Merged source and verification scope |
| --- | --- |
| Supplied CSV and CLI | Complete-file syntax and bar-domain diagnostics, the fixed three-family aligned-window comparison, and recurring Linux tests of actual CLI dispatch shipped. The opt-in window preflight reports scored rows and separate 20- and 50-row warmup eligibility. The opt-in spacing report summarizes validated row and interval counts and observed minimum and maximum elapsed seconds, with unavailable extrema for a single row; it does not establish expected cadence, missing bars or market-session coverage. The original one-operand diagnostic retains its output. [#65](https://github.com/Zkrausman/Gelt/pull/65) ([`1193ca42`](https://github.com/Zkrausman/Gelt/commit/1193ca42ad9752b3c07f3ecca4a25b879f0e3c7f)), [#66](https://github.com/Zkrausman/Gelt/pull/66) ([`feded2b1`](https://github.com/Zkrausman/Gelt/commit/feded2b163b4bb652aa026f942130e1a2daf9db0)), [#69](https://github.com/Zkrausman/Gelt/pull/69) ([`827fbc93`](https://github.com/Zkrausman/Gelt/commit/827fbc93be2a8c092ceb4ecb60adee55b5ddfd6a)), [#87](https://github.com/Zkrausman/Gelt/pull/87) ([`39b2ce76`](https://github.com/Zkrausman/Gelt/commit/39b2ce764b57ac19c23de6809feea513cc9b864c)), [#88](https://github.com/Zkrausman/Gelt/pull/88) ([`54b786a3`](https://github.com/Zkrausman/Gelt/commit/54b786a321fc078427860fd60678ef7d22f7e249)). |
| Synthetic G05 | The constructed daily-SPY checker validates supplied assertions and immediate-predecessor consistency. The source archive retains the exact constructed input and recomputes its projection on reopen. The lost-response change adds conformance coverage for retained raw-mark evidence, a recorded UNKNOWN dispatch and zero recorded executions; the lost response does not rule out an order beyond the record. [#74](https://github.com/Zkrausman/Gelt/pull/74) ([`93b517e1`](https://github.com/Zkrausman/Gelt/commit/93b517e1543284d50d47436c54ef1b48cd540e73)), [#76](https://github.com/Zkrausman/Gelt/pull/76) ([`f709faf7`](https://github.com/Zkrausman/Gelt/commit/f709faf7761a67125ebc4b2d9e587da502961796)), [#79](https://github.com/Zkrausman/Gelt/pull/79) ([`26361735`](https://github.com/Zkrausman/Gelt/commit/263617355aff51d014c2b06ff025c5f8ed5679b5)). |
| Scientific G04 | The parity verifier requires request-order ticker labels and a complete finite numeric weight vector, checks returned weights for feasibility and recomputes the objective, and requires nonnegative certificate magnitudes within existing limits. These changes concern the numerical reference verifier and its receipts. [#80](https://github.com/Zkrausman/Gelt/pull/80) ([`d2e2f25e`](https://github.com/Zkrausman/Gelt/commit/d2e2f25ecb99f14629e104cc2a2c0a3424068f17)), [#81](https://github.com/Zkrausman/Gelt/pull/81) ([`e295741a`](https://github.com/Zkrausman/Gelt/commit/e295741abcb73d2012af544c0c8ffe324e532d75)), [#82](https://github.com/Zkrausman/Gelt/pull/82) ([`e89b8a91`](https://github.com/Zkrausman/Gelt/commit/e89b8a9159e2f5685bc381f43709ea642d9e5075)). |
| Operator guidance and help | The onboarding instructions link the current offline tooling and operator workflow. CLI help identifies sample portfolio values for `status` and `telemetry`, including possible integration contact, and built-in sample positions for `monitor`. [#84](https://github.com/Zkrausman/Gelt/pull/84) ([`fcc8bcf2`](https://github.com/Zkrausman/Gelt/commit/fcc8bcf2de838fc25e10ff4c5facfb909a5125cf)), [#85](https://github.com/Zkrausman/Gelt/pull/85) ([`b616fb4f`](https://github.com/Zkrausman/Gelt/commit/b616fb4fcb7e6f91795a0fd4d04648c71717d765)), [#86](https://github.com/Zkrausman/Gelt/pull/86) ([`a0bba9d8`](https://github.com/Zkrausman/Gelt/commit/a0bba9d8658d301d9ba875a80b3b067e9c2cdfa1)). |

Hosted Go `build-and-test` passed on the PR and master events for all listed
changes. The path filters also selected V2 `node-foundation` and
`scientific-reference` for #74, #76, #79 and #80–82. Both jobs completed
successfully on the PR and master events. Hosted V2 and scientific checks
were not triggered for #65, #66, #69 and #84–88 because their changed paths
did not match those filters. [G05 V2 and scientific example](https://github.com/Zkrausman/Gelt/actions/runs/44022894206) ·
[G04 V2 and scientific example](https://github.com/Zkrausman/Gelt/actions/runs/45062847879) ·
[CSV Go PR check](https://github.com/Zkrausman/Gelt/actions/runs/45245327807/job/137940460707) ·
[CSV Go master check](https://github.com/Zkrausman/Gelt/actions/runs/45245885903/job/137942396987) ·
[#88 Go PR check](https://github.com/Zkrausman/Gelt/actions/runs/46220030153) ·
[#88 Go master check](https://github.com/Zkrausman/Gelt/actions/runs/46220205557)

The #88 delivery also records a separate exact-reviewed-head offline V2
worker/web run with 2,052 tests passed and 28 unsupported Windows skips.
The earlier interrupted attempt remains unknown. Neither this verification nor
observed spacing establishes data completeness, authenticity or operating readiness.

Qualification remains **NOT_READY**, production **CLOSED**, and operations
**DEFER**. These records establish merged source, synthetic conformance, and
numerical verification within the cited scopes. Deployment and operation
require separate acceptance. Actual data rights, calendar,
completion, finality, revision and timing, execution costs, and operating
qualification remain unresolved. Existing holds and historical unknown
outcomes continue to apply.

## Source status snapshot (2026-11-13; operations held)

Source deliveries through [PR62](https://github.com/Zkrausman/Gelt/pull/62) are
merged on master at `e6849e52`. The table supersedes older candidate, pending
review and pending merge wording below for these delivered scopes. Their accepted
source/privacy reviews, applicable local checks and automatic CI are retained
delivery evidence; they are not tasks to repeat or operating acceptance.

| Delivered source | Current capability and important limit |
| --- | --- |
| [PR45](https://github.com/Zkrausman/Gelt/pull/45), [PR46](https://github.com/Zkrausman/Gelt/pull/46), [PR47](https://github.com/Zkrausman/Gelt/pull/47) | Legacy backtest provenance/metric labels, fenced offline A64 retention/reopen, and declared adverse execution-price scenarios shipped. Simulated cash incorporates the modeled fill price without charging that effect twice; costs remain uncalibrated. |
| [PR48](https://github.com/Zkrausman/Gelt/pull/48), [PR49](https://github.com/Zkrausman/Gelt/pull/49) | The versioned [observed-snapshot evidence library](specs/A64-Observed-Snapshot-Evidence.md) and [read-only receipt command](specs/A64-Observed-Receipt-Inspection-Command.md) shipped. Supplier completion, finality and vintage remain unknown; the command does not acquire, repair or write inspected receipts. |
| [PR50](https://github.com/Zkrausman/Gelt/pull/50), [PR51](https://github.com/Zkrausman/Gelt/pull/51), [PR52](https://github.com/Zkrausman/Gelt/pull/52) | Offline BreakoutVol/cash/passive comparison, accurate unchanged-signal descriptions, and declared-window comparison with twenty preceding warmup bars shipped. The passive lot is capped at simulated $10 including entry fees. |
| [PR53](https://github.com/Zkrausman/Gelt/pull/53) | Fixed-50-close TrendConfluence comparison shipped: evaluation starts at index49 and the first possible strategy fill/passive entry is index50. Cadence/session eligibility remains unestablished. |
| [PR54](https://github.com/Zkrausman/Gelt/pull/54), [PR55](https://github.com/Zkrausman/Gelt/pull/55) | Declared-window and whole-input BreakoutVol displays now check reference events/nonfills against original OHLC, conditional on normalized signals. The older original-OHLC limitation is superseded for these displays; indicator decisions and input authenticity are not independently established. |
| [PR56](https://github.com/Zkrausman/Gelt/pull/56) | BreakoutVol rejects unavailable configured ATR history instead of discarding the helper error. Legitimately computed zero ATR and sufficiently supplied configurations retain their behavior. |
| [PR57](https://github.com/Zkrausman/Gelt/pull/57) | TrendConfluence selected-period comparison shipped with exactly fifty predecessor bars. This finite-prefix reseeded simulation is not a filtered full-history replay or a convergence guarantee. |
| [PR58](https://github.com/Zkrausman/Gelt/pull/58) | MeanReversion uses explicit uncalibrated ATR stop/target defaults of 0.5/1.5. Default and partial-override protections intentionally change; signal decisions and fully specified positive overrides are preserved. Historical or market-suitable calibration is not claimed. |
| [PR59](https://github.com/Zkrausman/Gelt/pull/59) | MeanReversion whole-input and selected-period comparison shipped. Period mode uses twenty predecessor bars and finite-prefix RSI reseeding; original-OHLC checking remains conditional on normalized signals. |
| [PR60](https://github.com/Zkrausman/Gelt/pull/60) | Default notification configuration resolution moves from import/startup to the first actual payload. Explicit configuration calls remain effectful; bounded nonblocking queue/drop behavior adds no retry, refresh, shutdown or delivery guarantee. |
| [PR61](https://github.com/Zkrausman/Gelt/pull/61) | `gelt help offline`, per-command help and sole help aliases expose existing supplied-CSV routes without opening data or entering configured services. Non-help admission and calculations are unchanged. |
| [PR62](https://github.com/Zkrausman/Gelt/pull/62) | Linux causal CSV commands validate the opened regular-file descriptor before parsing; regular-file symlinks remain supported and nonregular inputs are rejected. Arbitrary-filesystem latency, concurrent-write snapshots and authenticity remain unestablished. |

Hosted V2/browser/scientific workflows were path-excluded for the Go/docs-only
PR53–62 changes; exclusion is not a pass. Retained local V2/scientific checks and
unsupported Windows skips keep their original qualifications. These CLI changes
have no browser user flow; HTTP smoke is not browser acceptance. Earlier A64
hosted browser results remain evidence for their own exact candidates only.

**Unfinished work:** the separate machine-readable comparison/experiment-binding
candidate is locally implemented, but its adversarial review is incomplete and
an execution outcome remains uncertain. Continuation and candidate publication
remain held until that outcome is authoritatively reconciled; this update does
not resume, replace or authorize the held review. The local feature-explorer
provenance correction remains unpublished with its source-sharing review gate
unresolved. Qlib/RD-Agent execution and research campaigns remain deferred.
These dependencies do not reopen delivered scopes or establish ready work hours.

Qualification **NOT_READY**, production **CLOSED**, operations **DEFER**, and the
original unknown acquisition/closeout outcomes remain unchanged. No delivery
here establishes data authenticity, calibrated costs, profitability, qualified
runtime, actual trading or permission to activate operations.

## Historical roadmap snapshots

The remaining text is retained as historical planning and evidence. Read dated
statuses at their stated checkpoint. The older candidate sections for A64 and
causal comparison describe their pre-delivery scope; the current section above
records their completed delivery. Older ready-depth, permission and pending-gate
wording neither creates new work nor releases an unknown or held operation.

## Agent-first source delivery queue (2026-10-30; operations held)

The owner commissioned roadmap extension **and continued implementation** toward
agent-first automation. This supersedes older absence-of-implementation-authority
statements below only for bounded source work under this commission. It does not
release acquisition, actual qualification/campaigns, credentials, financial
actions or live promotion. Agent analysis/proposals stay separate from
deterministic validation/risk constraints and auditable execution interfaces.
The focused human UI supports oversight and intervention; charts remain deferred
unless they serve a concrete decision or explanation. [PR34](https://github.com/Zkrausman/Gelt/pull/34)
delivered that focused UI; it is not a new implementation task.

| Source outcome / state | Useful output and dependencies | Acceptance / tentative full effort |
| --- | --- | --- |
| **Delivered: agent inspection command, [PR35](https://github.com/Zkrausman/Gelt/pull/35)** | [One bounded stdin/JSON command](specs/Agent-A64-Inspection-Command.md) over the shipped whole-input assessor, including discovery, stable reasons/exit statuses and no effects. Reuses PR33 rather than another inference or engine. | Whole-input recomputation, exact limits and complete source/correction review; all local and hosted gates passed before and after merge. Original 8–14-hour human-equivalent estimate is historical, not ready depth or measured elapsed effort. |
| **Delivered: bounded constructed proposal validation, [PR36](https://github.com/Zkrausman/Gelt/pull/36)** | [Fixed proposal and whole-input verification command](specs/Agent-Constructed-PAMR-Proposal-Command.md), reusing existing pure PAMR validation and neutral sizing math. Exact input/policy/units/fee/cap bindings; constructed hypotheses remain distinct from inspected SPY253 data and G05 receipts. No order, lifecycle or provider activation. | Full source and bounded inventory-correction reviews; exact-head and post-merge local/hosted/compiled-entry gates passed. Original 12–20-hour human-equivalent estimate is historical, not remaining ready depth. |
| **Delivered: proposed prospective declaration preflight, [PR37](https://github.com/Zkrausman/Gelt/pull/37)** | [Fixed agent-facing declaration command](specs/Agent-Prospective-Declaration-Preflight.md): complete current/initial-predecessor consistency, date labels/declared UTC timing/revision bindings and missing evidence. Historical profiles remain unchanged; no dated future profile or actual operating case is admitted. | Two fresh source/privacy approvals, exact-head and post-merge local/hosted gates and seventeen compiled-pipe checks passed. The original conditional 12–20-hour estimate is historical, not remaining ready or observation depth. |
| **Delivered: compiled agent-command conformance, [PR38](https://github.com/Zkrausman/Gelt/pull/38)** | [Seventeen actual compiled child-pipe cases in canonical offline smoke](specs/Agent-Data-CLI-Conformance.md) for the three fixed data commands: discovery/rejection/usage, constructed declaration/revision, cross-identity rejection, quiet complete output and preserved holds. Reuses existing build/smoke, child environment and offline guard. | Two fresh source/privacy approvals; the valid-body/exit-74 negative control failed as expected and restored source passed. Required exact-head and post-merge local/hosted gates passed; merge `0dd5452` was remotely verified. No product command, operating campaign or qualification was added. Remaining effort for this source increment is zero; actual operating effort remains unknown. |
| **Delivered: opt-in causal offline backtester, [PR41](https://github.com/Zkrausman/Gelt/pull/41)** | Separate `Engine.RunCausal` close-signal/next-open model and strict CSV `backtest-causal` command (exact `BreakoutVol` only). Legacy Run/Result/backtest remain unchanged; gross diagnostics and final open model position are explicit. | Independent/adversarial source approvals, pinned scientific/G04 verification, Go/V2/CLI checks and remote/postmerge verification completed at merge `e515ef45`. One postmerge parallel V2 timeout is retained; the unchanged file and complete serial pipeline passed with existing assertions/deadlines. No costs/equity/drawdown model or operating qualification is implied. Remaining source-delivery effort for A is zero. |

These are tentative full source-engineering estimates, including tests, review,
fixes, integration and delivery—not measured agent elapsed time, a promise of
48-hour concurrent activity or observation coverage. Gelt contributes this queue
to the owner's cross-service work horizon; the parent coordinates the other
services. Dependency-ordered/proposed successors do not count as independently
ready jobs. Each is narrowed against the delivered source before execution; no
extra engine, paid service, benchmark or inference campaign is implied.

Actual supplier/rights, calendar/availability/completion/revision evidence,
runtime/handling/reviewer qualification, operating/economic policy and actual
shadow/paper/live outcomes remain separate gates. Qualification NOT_READY,
production CLOSED, operations DEFER and C07/C13/C14 UNKNOWN remain. No source
fixture, machine-readable assessment or deadline establishes trading readiness.
The declaration preflight does not implement or admit a dated future market
profile. That remains dependent on factual calendar/provider compatibility,
qualified availability/clock and completion/revision basis, plus exact accepted
window/supplier/consumer/operating-policy bindings. It is not independently ready
implementation or observation depth. No duplicate consumer proposal or new
generic workflow/recovery engine is needed for this source preparation.

## Delivery reconciliation (2026-11-02; operations held)

PR41 delivered the separately approved TASK_010-A source scope; it is not pending
implementation, review, scientific setup approval or merge. Its merge tree
matches the reviewed candidate, and exact-commit hosted Go CI passed before and
after merge. Local pinned Python 3.12.14/uv 0.12.19 scientific source/fresh-package
checks and parity passed. The original parallel postmerge V2 test timeout remains
a failed historical outcome: the unchanged 45-test file and complete V2 pipeline
subsequently passed with file parallelism disabled, without changing source,
assertions, test timeouts or production deadlines. No parallel-performance
qualification is inferred. Existing hosted V2/scientific path filters did not
select this Go/docs-only change; those jobs are NOT_TRIGGERED, not passes.

The completed source queue above does not establish more ready implementation
hours. That correction did not release a successor. The owner subsequently
approved narrower B1 funded accounting on November2; its local status follows.
The separately approved B2a declared-fee-only scope shipped in PR44; its
source-delivery evidence follows below. Slippage remains excluded. A proposed
machine-readable causal summary would need its own bounded source contract and
release; it is not a new engine, acquisition or trading task and is not counted
as ready depth. No runtime, supplier, window or handling evidence is manufactured.
The earlier provider-dependent reconciliation remains historical evidence of
unresolved operating dependencies. All sixteen checks, including C07/C13/C14, remain UNKNOWN;
qualification NOT_READY, production CLOSED and operations DEFER.

## TASK_010-B1 delivered source work (2026-11-02; operations held)

B1 was delivered in [PR43](https://github.com/Zkrausman/Gelt/pull/43), merge
`805d6b31d16dd4977e606ead1b6d0cb6f52378cd`, after complete independent/adversarial
source review, exact local Go/V2/scientific/CLI checks, hosted Go CI, ordinary
merge and remote/postmerge verification. The28 unsupported Windows legacy skips
remain skips; hosted V2/scientific were NOT_TRIGGERED for Go/docs-only paths.
Source delivery is not operating readiness. Earlier local/pending text in dated
specification sections is historical; [B1 scope/test history](specs/TASK_010_Historical_Backtester.md#task_010-b1-funded-accounting-source-candidate-2026-11-02)
retains its limits. A/legacy behavior is preserved.

## TASK_010-B2a delivered source work (2026-11-03; operations held)

The separate opt-in declared-fee-only replay shipped in
[PR44](https://github.com/Zkrausman/Gelt/pull/44), merge `b2255ffe`.
Two independent source/privacy reviews completed; both original reviewers closed
the documentation privacy redaction. Fresh postreview Go race/vet/build,
12 actual synthetic CLI cases, Linux V2 tests/build/smoke/import checks and pinned
scientific source/fresh-package/parity gates passed. The28 unsupported Windows
legacy skips remain skips; the existing serial V2 runner retained all assertions
and deadlines. Hosted Go CI passed on reviewed and merged commits. Remote/local
master and identical merge tree were verified; a new merged-commit binary passed
the same12 CLI cases. V2/scientific source checks apply to identical tree files,
not a new merge-metadata package or suite rerun. Hosted V2/scientific were
NOT_TRIGGERED for Go/docs-only paths, not passes.

The simulated10 modelUSD entry cap includes declared fees; no actual spending
is needed or enabled. Legacy/A/B1 behavior remains unchanged. Earlier candidate
statements in dated specification sections are historical evidence, not remaining
work. Remaining B2a source-delivery effort is zero. The owner subsequently approved the narrow legacy-report label/provenance
correction below; it is separate from B2a and does not enable new engine behavior. Slippage,
calibration, acquisition, actual qualification/trading and rebalancing remain held.
No readiness hours or operating observations are inferred from source delivery.
All16/C07/C13/C14 UNKNOWN; NOT_READY/CLOSED/DEFER remain.

## Approved legacy report boundary (2026-11-03; operations held)

The owner approved correcting existing legacy `backtest` CLI provenance and
metric wording without changing calculations. A pure reporting helper and
minimal main dispatch-branch edits are locally implemented: generated input is
explicitly wall-clock-seeded synthetic, supplied CSV is unqualified, `NetPnL`
is displayed as gross price PnL, and legacy drawdown is labeled realized-exit
on its model10000 baseline. Nonfinite/no-trade profit factors are undefined,
without inventing denominator evidence. Existing engine fields and A/B1/B2a
behavior remain unchanged; legacy human output text intentionally changes.
Working Go race/vet/build, pure formatter boundaries and actual synthetic CSV
comparisons passed. Complete independent/adversarial source/privacy review and
exact-head local/hosted/ordinary merge/remote gates remain pending. See the
[report contract and compatibility limits](specs/TASK_010_Historical_Backtester.md#legacy-cli-report-boundary-2026-11-03).
This is source work in progress, not operating evidence or new ready-hour depth.
All16/C07/C13/C14 UNKNOWN; NOT_READY/CLOSED/DEFER remain. Slippage, live acquisition,
calibration and trading remain held; the optional JSON wrapper stays deferred.

## Current dependency reconciliation (2026-10-31; operations held)

PR35–38 are delivered source capabilities, not pending implementation or ready
work depth. One specifically approved technical request was submitted once through
Alpaca's official support form; receipt was confirmed and a reply is pending.
The request asks whether `1Day` inclusive end bounds at the final bar's New York
midnight include the whole daily bar, and what supported completion,
collected-version or revision evidence applies to historical IEX daily bars with
`adjustment=all`. No answer or new provider evidence is established by submission.
No additional contact, polling or acquisition is scheduled here.

The source-linked private window/procedure planning was independently reviewed,
and its pagination correction confirmed. Its proposed dates, finite budget and
handling policy remain unaccepted and unscheduled; they are not an admitted case.
The approved finite adaptation remains 253 closes inspected, newest 65 eligible
chronological closes selected, then 64 adjacent exact relatives, with rejection
of unsupported ratios. It does not claim full 252-step history fidelity.

No further independently ready source/planning delivery was identified in the
current approved queue. The next dated-profile scope needs the provider answers
or an evidenced limitation, compatible calendar/eligible-bar mapping, qualified
clock/availability and actual handling evidence for copies, lifetimes,
cancellation/settlement, release and own acknowledgement, plus accepted exact
window, supplier/consumer and finite operating-policy bindings. Existing source
interfaces and constructed tests do not supply those deployed facts. Current
source ownership suffices for technical preparation; no new human role or repeat
engineering-objective decision is requested.

Once those facts support one concrete scope, narrow and review that source delta
with fail-closed identity, timing, revision and resource acceptance criteria.
Until then, ready successor depth is zero; full remaining engineering effort and
observation duration are unknown. Held acquisition, qualification and campaigns
are excluded from ready depth. All sixteen actual checks, including C07/C13/C14,
remain UNKNOWN; qualification NOT_READY, production CLOSED and operations DEFER.
This section updates current status only; dated outcomes below remain historical.

## Focused Gelt workspace (2026-10-29; source delivery revision)

The owner's explicit simplification direction supersedes the earlier preference
for a general OpenTerminal-style surface. Reuse Gelt's existing Next.js application
for candidate/evidence → readiness boundaries → recorded results; keep protected
research, history, owner session and disabled order/status controls. Remove the
unused widget/terminal surface and exclusive dependencies while preserving
required derived-code attribution and history. See the
[focused workspace specification](specs/Gelt-Focused-Evidence-Workspace.md).
This is UI/source simplification, not automatic conversion, data acquisition,
prospective-case admission, runtime qualification or a trading release.
NOT_READY/CLOSED/DEFER and C07/C13/C14 UNKNOWN remain. Existing dated roadmap
material below is preserved as history, not a new terminal maintenance mandate.

## Prospective evaluation protocol preparation (2026-10-28; documentation only)

[PR29](https://github.com/Zkrausman/Gelt/pull/29) shipped the finite inert SPY253/PAMR
inspection slice. The next approved planning output is the
[prospective shadow evidence and promotion protocol](specs/Prospective-Shadow-Promotion-Protocol.md):
one case registration, explicit readiness/supplier gates and fail-closed evidence
outcomes. It separates a qualified control mechanism, sufficient strategy evidence
and permission to transact; no legacy profit-factor/trade-count rule is adopted.
The next concrete dependency is one case-specific registration with justified
evaluation policy and actual input/runtime/handling/consumer suppliers identified
or missing facts stated. This is planning preparation, not an implemented policy.
Qualification remains NOT_READY, production CLOSED, operations DEFER and
C07/C13/C14 UNKNOWN. Acquisition, campaigns, trading and new implementation remain
held; no EOY readiness or observation adequacy follows from publishing this record.

## Finite reviewed-input inspection source slice (2026-10-28; operations held)

The separately approved [SPY253-to-PAMR inspection adapter](specs/SPY253-PAMR-Inspection.md)
inspects the full 253-close original, explicitly selects the newest 65 structurally
compatible closes and derives 64 exact adjacent relatives for one inert post-window
artifact. Repeating or oversized decimal ratios reject. This is a short-history
adaptation, not full 252-step fidelity or an actual eligible-market-data claim.
The new inspection identity remains separate from PR28's constructed lifecycle.
Source review and exact-head delivery gates remain required for this revision.

Actual closure, handling/reviewer admission, provider completion/revision and
causal availability evidence remain unresolved; C07/C13/C14 remain UNKNOWN.
Acquisition, capacity extension, qualification and shadow/paper/live execution
remain held. No operating approval follows from this source scope. The existing
December 31 target remains at risk; full operating effort and observation time
are unknown. Earlier source sections below remain historical context.

## Fixed PAMR consumer source revision (2026-10-28; operations held)

[PR26](https://github.com/Zkrausman/Gelt/pull/26) shipped the fixed G05 baseline
candidate/lifecycle/evidence slice; [PR27](https://github.com/Zkrausman/Gelt/pull/27)
shipped the selected PAMR mathematical converter and inert artifact. This revision
adds the separately approved [fixed PAMR synthetic consumer](specs/PAMR-Synthetic-Consumer.md):
two declared risk/reserve assets, quarter-scale floored exposure, exact sizing,
durable once-only prefix consumption, existing configured lifecycle and protected
simulated outcome/reopen evidence. The consumer's source implementation approval
is not outstanding. Full source review and normal delivery gates govern this
revision; no fixture result supplies operating permission.

The next usable source capability is one reproducible constructed conversion →
entry/observed partial or full fill/cancel → cash exit → evidence/reopen chain,
with failed/forged/stale/UNKNOWN paths fenced. It is not general automatic paper
conversion or an actual shadow campaign. Quarter exposure and the reserve mapping
are explicit consumer adaptations, not full PAMR portfolio fidelity. Independent
review, exact-head CI and merge receipts identify delivered source; they do not
establish installation, qualification, profitable performance or live readiness.

Ready follow-on work remains the existing bounded reconciliation of actual input,
handling/runtime, consumer admission and evaluation-protocol prerequisites using
the accepted Linux/SPY253 records. Actual acquisition, qualification, campaigns,
promotion execution and trading remain held and require their own concrete scope.
Production is CLOSED, operations DEFER and SPY253 C07/C13/C14 remain UNKNOWN.
The December 31 target remains at risk; full remaining operating effort and
observation time are not established. The dated sections below are preserved as
history and are superseded by this paragraph only for the current source slice.

## Current delivery and next gates (2026-10-27; Linux, operations held)

The published foundation is [PR24 / `599862f`](https://github.com/Zkrausman/Gelt/commit/599862fca9adff9fb5a746e09094d55ce6a85771), following PR22–23.
This source revision adds the [versioned baseline candidate integration](specs/Candidate-Shadow-Synthetic-Integration.md); its source/synthetic scope was separately approved. It does not supply automatic Paper2Agent conversion or operating admission.
This section supersedes current-readiness statements in the dated snapshots below;
those snapshots and legacy completion checkboxes remain historical evidence, not
permission to collect data or operate the current V2 trading path. The MVP and its
actual operating journey are not declared accepted by these source deliveries.

| Source increment | Usable source capability | Boundary and controlling record |
| --- | --- | --- |
| [PR22: byte-review kernel](https://github.com/Zkrausman/Gelt/pull/22) | Bounded original-byte checks, private completion linkage and evidence-linked lifecycle. | [Kernel specification](specs/Alpaca-Byte-Review-Kernel.md): accepted document v1.3 / consumer 1.1; sixteen checks; constructed and explicitly simulated conformance are not actual operating proof. |
| [PR23: original-process adapter](https://github.com/Zkrausman/Gelt/pull/23) | Original-object reservation, privately linked checker completion, one immutable emission and separate acknowledgement. | [Adapter specification](specs/Original-Process-Review-Adapter.md): original fixed BRCFIX scope; no acquisition or production-enable surface. |
| [PR24: SPY253 inspection](https://github.com/Zkrausman/Gelt/pull/24) | Inspect variable connector-issued SPY253 originals and authenticate incomplete/rejected review results. | [Profile specification](specs/SPY253-Review-Profile.md): separate private evidence states; no manufactured completion, revision, candidate or handling facts. The legacy fixture API remains separate. |
| [Baseline candidate integration](specs/Candidate-Shadow-Synthetic-Integration.md) | Fixed G05 evaluation to configured G06 sizing/lifecycle, candidate-bound durable evidence, protected dispatch-backed result and read-only reopen. | Constructed/SIMULATED_ONLY source conformance; no automatic conversion, actual campaign, qualified handling or live authority. G07/G08 legacy projection labels remain unchanged. |

PR24 passed two fresh, distinct complete source/privacy reviews, 391 focused
synthetic/baseline tests and required local checks on the reviewed and merged
heads. Hosted Go, scientific and applicable protected-browser gates passed before
and after merge; the PR's checks and merge identify that delivery. These are
source-verification results, not actual data, market calibration, runtime
qualification, installation or trading acceptance.

### Existing decisions and unresolved evidence

- **Linux target:** follow the [Linux-only delivery decision](../AGENTS.md#owner-authorized-linux-only-delivery-scope-2026-10-13)
  and the existing [admission boundary](specs/Original-Process-Review-Adapter.md#verification-and-delivery-boundary).
  Selecting Linux, source hashes and successful fixtures do not establish a trust,
  exposure/copy, cancellation or settlement profile. Historical Windows results
  are retained; Windows is not a current delivery gate.
- **SPY253 policy:** the accepted planning decisions are carried in the shipped
  [frozen policy and evidence treatment](specs/SPY253-Review-Profile.md#frozen-policy-and-evidence-treatment).
  The proposed window/checkpoint stays frozen; a new window requires a separate
  revision. Scheduled close, elapsed waiting, matching declarations and locally
  bound pages do not prove actual completion or provider-atomic adjustment vintage.
  Unknown evidence stays unknown; permanent vendor immutability is not a universal
  prerequisite. Private planning packets are not published by this summary.
- **Operating admission:** production remains `CLOSED`, operations `DEFER`, and
  closure/revisions (C07), reviewer admission (C13) and handling (C14) remain
  `UNKNOWN`. Actual input rights, availability/calendar/freshness, revision evidence,
  economic/risk policy and supported producer/reviewer/acceptor facts remain
  dependencies. No actual admitted SPY253 dataset is established by PR24.

### Next work: ready preparation versus proposed or held execution

These are existing dependency labels, not new external issue IDs or new execution
approvals. Ready preparation is not a claim that another task is running.

| Readiness / owning dependency | Decision and bounded output | Dependencies and acceptance |
| --- | --- | --- |
| **Independently ready: source-only evidence reconciliation** within existing planning authority | Amend the existing Linux/SPY253 admission record with the smallest concrete evidence operation or exact unsupported interface; do not create a duplicate generic plan. | Reuse shipped source and retained decisions. Name the accountable evidence supplier or mark it unestablished; specify inputs, finite outputs/limits and success/failure/unknown criteria. No new model campaign, provider call, implementation or qualification is implied. |
| **Proposed, not execution-authorized: Linux qualification** | Select an evidenced consumer/reviewer/acceptor and handling profile, then propose one bounded qualification procedure. | Actual supported interfaces and a separate procedure release are required. Acceptance must bind original bytes and authenticated verdicts, reviewer exposure/copies, cancellation, own acknowledgement and actual settlement evidence; local reference dropping or process exit is not complete release. Do not invent a supplier/profile or ask the owner to assemble technical paperwork. |
| **Held: H-INPUT → H-G05-RECEIPT** | Separately authorize a finite acquisition/review only after its prerequisites, then accept the exact input/receipt or record rejection/incompleteness. | Actual entitlement and handling/admission evidence, justified window/calendar/freshness and honest revision/pagination treatment. Preserve three-page limits, all sixteen checks and original identities; no fourth request, automatic retry or unknown-to-pass conversion. Public planning evidence is not account-specific qualification. |
| **Held: H-G06-CONSUMER → H-FINITE-RUN → H-G07/H-G08** | Establish qualified downstream consumer/runner mapping before an actual simulator or paper campaign, durable outcome/readback and later separately controlled live readiness. | Accepted input plus explicit units/caps/risk/effect authority, actual execution/fill/cash/position and settlement evidence, durable UNKNOWN fencing and run-linked protected views. Existing constructed/simulated conformance is not an actual campaign; no automatic live promotion or trading authority follows. |

No supported full remaining execution estimate is established while these
interfaces and evidence are missing. Source-test counts are not engineering-day
coverage, an elapsed schedule, a performance benefit or a trading-readiness claim.
This roadmap maintenance releases no acquisition, qualification, simulator/paper/live
run, account/credential/security change, held retry or new product implementation.

### EOY outcome and primary next capability

**Target: December 31, 2026 — Paper2Agent conversion → shadow trading → gated
live-promotion readiness. Assessment: AT RISK.** Shipped source is useful, but no
accepted automatic trading-paper conversion → actual shadow → promotion-evidence
chain is established. [G04's selected covariance reference](specs/G04-Runnable-Paper-Package.md)
and [G05's sign-return rule](specs/G05-Shadow-First-Rules-Core.md) are separate
components, not verified conversion lineage. The [selected-paper milestone](specs/ZAR-209-Research-to-Shadow.md)
ends at recommendation/rejection; the [automatic lifecycle goal](specs/Automatic-Strategy-Lifecycle-Goal-Clarification.md)
previously left implementation unplanned. The deadline adds a planning target,
not implementation, operating or financial authority.

**Approved baseline source slice:** one versioned G05 baseline candidate → existing
configured synthetic lifecycle → durable evidence/protected read/reopen, or a
truthful rejection/unavailable result. The [completion specification](specs/Candidate-Shadow-Synthetic-Integration.md)
records implemented interfaces, tests, boundaries and delivery gates. A new approval
for that same source slice is not outstanding. This is source conformance, not an
actual shadow campaign, full workflow completion, G04 conversion or trading readiness.

- The fixed artifact/manifest and existing G05 receipt/sizing checks retain distinct
  source, configuration, policy, candidate and input identities. Supplied hashes
  remain bindings rather than independent external provenance.
- Existing stores and protected fixture reads retain simulated fills, fees,
  cash/positions and uncertainty. Reopen restores no operating authority. Valid
  no-effect artifacts are retained without inventing an order-backed result.
- The grouped CLOSED/DEFER record preserves real input, revision/pagination,
  runtime/handling/reviewer/settlement and economic dependencies as unestablished.
  No supplier/trust profile or real SPY253 candidate is manufactured.
- Complete independent/adversarial source/privacy review, exact-head verification,
  normal CI/merge and remote verification govern delivery. Their receipts do not
  establish operating qualification or permission to transact.

The original estimate for this bounded source/synthetic slice was **5–10
human-equivalent engineering days**, including tests, review and integration,
conditional on interface reuse. It is a planning estimate, not elapsed agent time,
measured savings or remaining EOY effort. Full remaining conversion, external
capability, qualification/acquisition, prospective observation and promotion work
remain unestimated while their concrete interfaces/protocols are missing. Old
conditional estimates overlap and must not be summed.

**Next independently ready preparation:** use the existing G04/G05 and new typed
artifact contracts to bound one actual trading-reference conversion/fidelity
proposal and the grouped operating-evidence prerequisites. Name an evidenced
runtime/supplier or the exact missing interface; do not create another generic plan
or ask the owner to assemble code/keys. Automatic conversion implementation,
qualification, provider calls/acquisition, actual simulator/shadow/paper campaigns,
live orders, security/access/retention changes and held retries each retain their
separate scope boundary. None is released by this source milestone or deadline.

**Critical path:** choose the bounded trading reference and conversion/artifact
contract; join verified conversion/fidelity with accepted data/runtime/handling;
prove the finite shadow consumer and durable outcome; accrue the predefined
strategy evidence; then qualify promotion/recovery controls and release acceptance.
A technical promotion mechanism, sufficient evidence to promote a strategy and
permission to transact are three separate gates. A correct mechanism may promote
nothing; no profitability or performance is promised.

**Parallel work:** independent fixture/privacy and source review can overlap
against frozen artifacts with one source writer and serialized shared controls.
Conversion-fidelity and promotion-policy source preparation can proceed within the
existing planning mandate; their new code or execution still needs a bounded
scope. Prospective observation cannot be replaced by parallel coding or counted
as ready while admission is held.

| Proposed checkpoint (America/New_York) | Required outcome; not a promised date or automatic release |
| --- | --- |
| **November 3 — decisive checkpoint** | Bound the one-case EOY acceptance scope, artifact/runner interfaces, suppliers and evaluation/observation protocol; prepare concrete source/qualification approval scopes and re-estimate full remaining effort. The baseline constructed slice is separately approved; retain ZAR-209's MVP sequencing gate for actual conversion/research operation or obtain a precise scope change. If these cannot be established, the operational EOY outcome is not currently supportable and must be re-scoped. |
| **November 10 — earliest useful integrated demo to aim for** | Inspect/reproduce this revision’s constructed baseline candidate → evaluation → finite lifecycle/evidence/reopen result; separately bound any automatic conversion or nonfixture demonstration. Prove interfaces/failure handling without claiming general paper understanding, actual market shadow or conversion fidelity. This remains a proposed checkpoint, not an operating release or ETA. |
| **November 17 — actual-shadow start readiness** | Separately approved actual input and qualified runtime/consumer bindings support the first finite observation. Verify that the chosen protocol can still obtain enough evidence; do not shorten its standard to fit December. |
| **December 1 — durable integration** | Inspect actual candidate/run lineage, observations, restart/reopen and duplicate/UNKNOWN/adverse behavior. Keep simulated fills separate from broker facts; stop/re-scope missing evidence. |
| **December 15 — control mechanism** | Independently reviewed promotion/demotion/halt/risk/authority mechanism and bounded recovery evidence under approved procedures; no automatic eligibility from mechanism success. |
| **December 22 — release-candidate decision** | Freeze candidate/control/policy versions, finish required reviews and checks, and classify strategy evidence as eligible, rejected or insufficient. Remaining time is not a guaranteed correction buffer. |
| **December 31 — gated readiness** | Accept only the technical readiness supported by passed gates. Strategy-specific evidence and a separate user-controlled initial live-activation/transaction handoff remain necessary. The deadline adds no routine per-strategy manual-click policy or permission to trade. |

October 27 to December 31 is 65 calendar days, not 65 days of ready work or proof
of an adequate shadow sample. The next decisive checkpoint is a bounded actual conversion case, supported
operating-evidence suppliers and predefined evaluation/observation protocol;
no completion probability, observation adequacy or profitable outcome is asserted.

### Historical snapshots retained below

Read each older status and backlog at its stated checkpoint. Unfinished historical
publication/approval wording does not reopen an exhausted attempt or override the
current source receipts and operating gates above.

## Current V2 status (2026-10-06; partial, execution disabled)

Source was checked at [master `d78c39f`](https://github.com/Zkrausman/Gelt/tree/d78c39f146a18a567b3cf6a836eb51bd5ab27ae9).
V1 Go code, history and guardrails remain preserved. V2 includes the offline
foundation, protected M3 account-connection boundary, worker-owned M4 SQLite
ledger, internal M5 order lifecycle, M6 connection/simulation UI, M7 read-only
ledger history and a partial M8 home workspace. The M5 lifecycle and synthetic
companion components are not wired into a production order path. Production
execution, preview, confirmation, dispatch, cancellation and reconciliation
capabilities remain false.

Hosted Go, Ubuntu Node 22 and native Windows Node 22 checks passed for that
source head; [exact jobs and retained failures](../v2/README.md#current-source-and-hosted-disposition-2026-10-06)
are recorded in the V2 README. These automated offline checks do not establish
live OAuth/browser/provider compatibility, owner-machine portability or release
acceptance. **M8 remains open.** Exact-order authorization, supervised
reconciliation and explicit owner acceptance remain separate gates; see
[ZAR-219](specs/ZAR-219-Integrated-Offline-Trading-Screen.md).

## Historical M2 foundation snapshot — ZAR-213 (2026-09-18)

The following snapshot describes the M2 checkpoint only; the dated current status
above supersedes its module-absence and pending-gate statements.

Owner capability GO authorizes the non-executing OpenTerminal-derived foundation
under `v2/`; V1 Go code/history/guardrails remain intact. The web landing page,
market backend and disabled worker run offline on loopback, without brokers or
the legacy daemon. See the [M2 specification](specs/ZAR-213-V2-Baseline.md) for startup commands,
exact upstream pin/license/import accounting, security boundaries and actual
local checks. M3 account protection, M4 ledger and M5+ orders are **not** present.
Parent-owned archival publication, PR/CI and review gates are not claimed here;
stop before merge. Earlier V1/cloud roadmap material below is historical context,
not authority to deploy or trade.

## Gelt v2: execution-first MVP (partial implementation; M8 open)

### Original planning decision and authority boundary

[ZAR-210: Execution-first MVP epic](https://linear.app/geltagentictrading/issue/ZAR-210)
precedes research. [ZAR-211: approved scope, runtime and release gates](specs/ZAR-211-Scope-Runtime-Release-Gates.md)
records one local owner/account/crypto pair, manually confirmed bounded BUY plus
cancel/halt/reconciliation/history/restart recovery, the Next.js/React workspace
and separate Node/TypeScript worker with sole-writer SQLite ledger. The timeline
is required; compatible candle markers are conditional. The proposed at-most-$10
fee-inclusive ceiling is not order authorization.

Owner-reviewed capability GO (212) precedes preservation/baseline work (213).
The live DAG is 211→212→213; 213→214,215; 214+215→216; 214→217;
215→218; 216+217+218→219→220→221→222→210→209, followed by post-MVP
entry work 223/224. Parent epics do not block their own children. Offline safety,
separate exact-order approval, supervised reconciliation and explicit owner
acceptance remain separate gates. No product implementation, broker/account
access, reset/import, preservation publication, merge or deployment is authorized
by this planning record. V1 history and current Go guardrails remain preserved.

## Gelt v2: first post-MVP milestone (planned)

[ZAR-209: Research-to-Shadow Pipeline — Paper2Agent Fork](specs/ZAR-209-Research-to-Shadow.md)
adds one selected paper, an isolated versioned candidate, reproducible evaluation,
shadow observation, and an owner-reviewed recommendation. It depends on acceptance
of the execution-first MVP; it does **not** authorize automatic live promotion.
See the linked specification for the editable tldraw roadmap and authority boundaries.

## Future product goal: automatic strategy lifecycle (implementation unplanned)

The intended product automatically evaluates strategy eligibility, promotes
qualifying strategies into live trading, and demotes or stops strategies under
an explicit policy. Routine strategy management must not require manual
per-strategy owner decisions.

Implementation is unplanned; this goal adds no tasks, thresholds or performance
claims. Evidence requirements, exposure and loss limits, safe rollback and
shutdown remain requirements for any later implementation. The historical
auto-promotion backlog below provides context, not a selected implementation plan.
Its legacy approval labels, task breakdown and example thresholds are historical
only; they do not define the plan, policy or implementation authority for this
future goal. A future implementation plan remains to be established.

This goal does not expand the current simulation/research delivery or release
G05/G06 holds. Real-money activation and financial transactions require user
handoff; this roadmap update authorizes neither.

The phases below retain historical roadmap context. In particular, the legacy
Phase 13 auto-promotion proposal and Phase 10 cloud plan are not part of the
execution-first MVP; auto-promotion is also not part of ZAR-209. This documentation change
does not retire existing backlog items or declare the execution-first MVP accepted.

## Phase 1: Architecture Scaffolding & Risk Governance (Completed)
- [x] **Project Scaffolding**: Initialize the repository with project-local issue tracking and documentation links.
- [x] **Risk Governance Engine (`pkg/risk`)**: Implement position percentage caps, trade size limits, and stop-loss rules.
- [x] **Robinhood MCP Configurator (`pkg/robinhood`)**: Manage Robinhood MCP server connection details.
- [x] **Squire Integration Manifest (`.squire.json`)**: Connect Gelt with Squire release auditing.

## Phase 2: Robinhood MCP Live Integration & Test Execution (Completed)
- [x] **Robinhood MCP Server Binding**: Wire official Robinhood Agentic Trading MCP URL (`https://agent.robinhood.com/mcp/trading`) into local config.
- [x] **Portfolio State Sync**: Pull live equity positions, cash balances, and buying power for dedicated Agentic accounts.
- [x] **Live Order Execution**: Validate pre-trade risk and execute live market buy & sell orders (verified with $1 SPY trade fill).

## Phase 3: Technical Indicators & Screener Engine (`pkg/signals`) (Completed)
- [x] **Technical Indicator Pipeline**: Compute 20/50/200 EMA, MACD, RSI-14, VWAP, and Bollinger Bands on target equities (`pkg/signals`).
- [x] **Dynamic Screener CLI (`gelt scan`)**: Universe screening and ranking by Confluence Score (`gelt scan`).

## Phase 4: Market Data Suite & Macro Engine (`pkg/data`) (Planned)
- [x] **FRED Macro Ingester**: Free API adapter tracking 10Y/2Y Treasury yield spreads, CPI/PPI inflation, and interest rate trends.
- [ ] **SEC EDGAR Filing Monitor**: Ingest 8-K/10-K filings and earnings surprise events in real-time.
- [x] **Zero-Cost Sentiment Ingestion**: Local text sentiment scoring for financial headlines and market news.

## Phase 5: Strategy Backtesting & Portfolio Risk Governance (`pkg/backtest` / `pkg/portfolio` / `pkg/thesis`)
- [ ] **Event-Driven Backtest Simulator**: Historical trade replay engine calculating Win Rate, Sharpe Ratio, Profit Factor, and Max Drawdown. The approved [TASK_010/ZAR-235 execution/accounting audit](specs/Legacy-Backtest-Execution-Accounting-Audit.md) prepares causal-fill, cost and close-mark metric corrections; TASK_010-A was delivered in [PR41](https://github.com/Zkrausman/Gelt/pull/41), merge `e515ef45`, with independent/adversarial source review, pinned scientific/G04 verification, Go/V2/CLI checks and remote/postmerge verification. The original parallel V2 timeout is retained; the unchanged file and complete serial pipeline passed with existing assertions/deadlines. Legacy Run/backtest remain unchanged; this is not operating readiness. [A source contract and verification limits](specs/TASK_010_Historical_Backtester.md#task_010-a-opt-in-causal-source-candidate-2026-11-01) distinguish source from operation. TASK_010-B1 funded cash and close-mark accounting shipped in PR43; the separate B2a declared-fee-only scope shipped in PR44 with source reviews, local/hosted checks and ordinary merge/remote verification. Slippage remains excluded; no operating readiness is established. Cost-aware rebalancing is deferred.
- [x] **Portfolio Correlation Matrix**: Multi-ticker correlation guardrails preventing over-concentration in correlated sectors (`pkg/portfolio`).
- [x] **ATR Trailing Stop Engine**: Dynamic trailing stops and mandatory >2:1 Risk-to-Reward ratio enforcement (`gelt monitor`).
- [x] **Beads Brain Thesis Logger (`pkg/thesis`)**: Automatically log execution rationales directly to `GELT_BEADS_BRAIN_PATH` and local journal (`gelt thesis`).

## Phase 6: Strategy Catalog & Regime Selector (`pkg/strategies`) (Completed)
- [x] **Strategy Interface & Registry (`pkg/strategies`)**: Modular Go `Strategy` interface and registry (`gelt strategies`).
- [x] **Trend Confluence Strategy**: 20/50 EMA + MACD + RSI momentum engine (`TrendConfluence`).
- [x] **Mean Reversion Strategy**: Bollinger Band bounce + RSI oversold/overbought engine (`MeanReversion`).
- [x] **Breakout & Volatility Strategy**: ATR expansion + volume surge breakout engine (`BreakoutVol`).
- [x] **VWAP Rebound Strategy**: Intraday VWAP institutional support/resistance pullback engine (`VWAPRebound`).

## Phase 7: Trading Plan Engine & Multi-Strategy Ensemble (`pkg/plans`) (Completed)
- [x] **Trading Plan Abstraction (`pkg/plans`)**: `TradingPlan` interface orchestrating multiple weighted strategies from the catalog.
- [x] **Built-In Trading Plans**: `IntradayAlphaPlan`, `RangeBoundDefensivePlan`, `BreakoutExpansionPlan`.
- [x] **Active Plan Switching (`gelt plan set`)**: Single-command active trading plan switcher (`gelt plan active` / `gelt plan list`).

## Phase 8: Shadow Trading & Forward-Test Engine (`pkg/shadow`)
- [ ] **Parallel Shadow Evaluator (`pkg/shadow`)**: Run non-active plans side-by-side with live trading on every 15-min cycle.
- [ ] **Shadow Journal Persistence**: Log paper fills, trailing stops, and virtual PnL to `~/.gemini/gelt_shadow_journal.json`.
- [ ] **Performance Leaderboard CLI (`gelt shadow`)**: Real-time comparative leaderboard comparing live account PnL vs shadow plan performance.

## Phase 9: AI Agentic Orchestration & Antigravity Agent API (`cmd/orchestrator` / `pkg/agent`)
- [x] **Antigravity Agent Client Bridge (`pkg/agent`)**: Multi-turn agent client bridge with path traversal safety and `~/.gelt/regime_matrix.json` write-locking (`ZAR-73`).
- [ ] **Antigravity Agent API Integration Proposal (`techPlan-gelt-agent-api-001`)**: Upgrade `AIChoice` / `AI_Choice_Crypto` from single-turn REST calls to multi-step agentic research loops.

## Phase 10: GCP e2-micro 24/7 Cloud Deployment (`docs/specs/EPIC_GCP_Cloud_Deployment.md`)
- [x] **Cross-Compilation PowerShell & Bash Pipeline (`ZAR-76`)**: Scaffolding `scripts/build-cloud.ps1` and `scripts/build-cloud.sh` for Linux CGO target binaries.
- [ ] **Terraform Always-Free Infrastructure (`ZAR-77`)**: Deploying GCP e2-micro compute instance, static IP, and $0 budget cap alerts.
- [ ] **Cloud-Run Killswitch & GCP Guardrails (`ZAR-78`)**: Auto-trigger cloud killswitch when monthly budget limit is approached.
- [ ] **Systemd Daemon & Health Service (`ZAR-79`)**: Running `gelt daemon` 24/7 with automatic restart and systemd health monitoring.

## Phase 11: Macro-Regime Signal Filtering & Volatility Circuit Breakers (`docs/specs/EPIC_Regime_Aware_Filtering.md`)
- [x] **Macro Trend Alignment Gate (`ZAR-80`)**: Configurable EMA 20/50 filter rejecting long buy signals during bear regimes at strategy and plan levels.
- [ ] **Volatility Circuit Breakers (`ZAR-81`)**: ATR chop filter pausing mean-reversion entries during low-volatility compression.

## Phase 12: LLM Meta-Evaluator Risk Officer (`docs/specs/EPIC_LLM_Meta_Evaluator.md`)
- [x] **Signal Interception Layer (`ZAR-82`)**: Intercepting strategy Buy/Sell signals and packaging order book, price action, and indicator context into `SignalContextPayload`.
- [ ] **LLM Pattern Verification Gate (`ZAR-83`)**: Dispatching intercepted signal context payloads to LLM Meta-Evaluator for final authorization before execution.

## Phase 13: Shadow-to-Live Auto-Promotion Engine (`docs/specs/EPIC_Shadow_Promotion_Engine.md`)
- [ ] **Shadow Performance Evaluator (`ZAR-84`)**: Tracking Win Rate, Profit Factor, and Drawdown of shadow strategies against quantitative promotion thresholds.
- [ ] **Hot-Swap Engine & Demotion Circuit Breaker (`ZAR-85`)**: Autonomously promoting high-performing shadow strategies to live capital and demoting decaying plans back to shadow.


## Separately approved A64 observed-snapshot source scope

The [versioned offline evidence library](specs/A64-Observed-Snapshot-Evidence.md)
is the current bounded implementation for the selected engineering-integrity
case: complete observed bytes through inspection, whole-input assessment, one
owner-bound receipt and read-only reopen. Tests use synthetic transport only;
completion/vintage/finality remain explicitly unknown. Historical schemas and
operating gates are unchanged. Its contract review and nonblocking transitive
storage correction are accepted; source reviews, fresh final-head verification
and ordinary draft PR/CI remain source-delivery gates. New PR merge is separate.
No remaining-hour or observation-depth claim is supported. This section concerns
this newly approved source scope only; it does not replay, resolve or replace any
uncertain historical closeout or acquisition handoff. No actual provider run,
qualified runtime, trading consumer or operating admission is scheduled.


## Approved read-only A64 receipt command (source candidate)

PR48 delivered the separate observed-snapshot evidence library at merge
`1c2ac4e2`, with ordinary merge and green Go/V2/browser/scientific postmerge CI.
The owner separately approved a finite offline agent command to inspect an
existing receipt through that library's read-only reopen and recomputation.
The [new command specification](specs/A64-Observed-Receipt-Inspection-Command.md)
preserves historical schemas, explicit unknowns and every operating hold.
Implementation and focused synthetic checks are source work; complete independent
source/privacy reviews, fresh final-head verification and draft PR/CI remain
pending. The scope stops before ready/merge or actual use. No provider acquisition,
repair, trading, qualification, deferred wrapper or uncertain closeout is released.


## Approved offline causal comparison (source candidate)

The separately approved [comparison](specs/TASK_010_Causal_Comparison.md) adds
one strict-CSV BreakoutVol strategy replay beside cash and a single passive lot,
using existing declared fee/execution-price accounting. It serves the offline
owner/assistant consumer; it does not consume A64 receipts or operate a runner.
Implementation and synthetic source checks precede complete independent and
adversarial artifact review, fresh final-head verification, then draft PR/CI.
Ready/merge authority remains separate. Existing historical entries and uncertain
closeout/acquisition handoffs are not resolved by this new scope. No provider
calls, live inputs, trading, promotion or qualification are released; operational
state remains NOT_READY / CLOSED / DEFER. Further window/catalog proposals are
not part of this approval.
