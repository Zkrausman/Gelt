# Paper runner under systemd — offline draft

**Keep disabled.** This is a design and synthetic verification checklist
for Linux. It supplies no unit, activation procedure or authority to contact a
provider, spend money or change paper orders.

## Source review at `e31f44c8120e4a9f4c346f5f45fd95fa497b0efa`

- The [legacy unit](gelt-shadow.service) specifies `Restart=always` for the
  [shadow daemon](../pkg/shadow/daemon.go). Its lock, PID check and cycle status do not establish
  paper readiness, quote freshness or spend coverage. Do not reuse that unit.
- The [M18 runner](../cmd/gelt/shadow_runner.go) defaults to dry run. Paper
  operations use a [separate lock, control state and journals](../pkg/shadow/paper_runner_control.go).
  The [kill switch](../cmd/gelt/shadow_runner_paper.go) requires a successful
  latch before cancellation. The drain processes at most 100 batches of up
  to 50 orders. It rejects missing or still-open observations and requires an
  empty open-order list. A halt alone cannot confirm cancellation.
- The [lockout test](../pkg/shadow/paper_runner_control_test.go) checks that
  pending reconciliation blocks clearance after reopening the store in the
  same process. It does not test a separate-process crash.
- The [V2 fixture parser](../v2/web/lib/daemon-evidence.ts) suppresses all readings when
  uncertain or stale, including a previous halt. Its 60-second expiry applies
  only to synthetic data. The [advisory ledger](../pkg/ai/budget_store.go)
  limits new mock reservations to $90 gross per UTC month including spent
  and reserved amounts. The [advisory adapter](../pkg/ai/responses_boundary.go)
  blocks provider dispatch in code.

## Proposed systemd boundary

Keep boot activation and automatic restarts disabled. Require one supervised
foreground process, a dedicated unprivileged identity, private persistent state
and one writer. Require finite cycle and shutdown deadlines before supervision.
On shutdown, block new work first and bound the wait for durable settlement.
An expired deadline leaves unresolved work pending for the operator.

Keep credentials out of unit text and logs. Never automate paper confirmation.
Accept only `https://paper-api.alpaca.markets` with optional `/v2` and trailing
slash. Reject redirects, ambiguous URLs and all live alternatives.

## Proposed operator decisions

| Condition | Required response before any new work |
| --- | --- |
| Stop request, crash, timeout or competing owner | Block admission. Preserve the baseline, journals and pending intent. Process exit proves neither cancellation nor a durable halt. Never remove a lock or recreate state to recover. |
| Kill switch, breaker, pending reconciliation or ambiguous submission | Keep halted. Require durable latch evidence and independently confirmed cancellation outcomes. Reconcile the original intent only, never replay a submission. An incomplete cancellation, unreadable journal or failed persistence requires operator review. |
| Cap evidence missing, stale, future-dated, incomplete or for another scope or month | Deny paid work and any cycle that depends on it. Keep outstanding reservations held. Never substitute zero spend, a fresh UI snapshot or an assumed cap. Preserve the independent safety-stop path. |

**Recovery proposal.** Permit at most one operator-reviewed, read-only recovery
assessment per incident before escalation. Before considering release, require
exclusive ownership, valid durable state, fresh and complete risk and quote
evidence, no open orders or positions, and no pending reconciliation.
A healthy observation cannot clear
a latch. [Explicit clearance](../pkg/shadow/lockout.go) and breaker reset are
separate decisions. Reset requires a later New York session and must preserve
an operator halt. Any uncertainty leaves admission closed.

**Spend evidence proposal.** Require an approved evidence source, scope, UTC
window, clock and expiry rule. No agreed expiry means unavailable. The
[proposed isolated provider limit](../docs/specs/Offline-OpenAI-Advisory-Budget-Boundary.md)
of at most $100/month is unverified. Even verified evidence cannot enable
dispatch. Require settled spend plus outstanding holds plus the worst-case
next reservation to fit the local ceiling. Preserve unknown liabilities and
overrun pauses across recovery. Paper risk limits remain independent.

## Portable incident note

Build a plain-text note from an allowlist. Include only the public build
revision, evidence class, UTC observation time, coverage counts, freshness,
cap-evidence state, halt state, reconciliation state and a fixed reason code.
Use `unknown` for absent readings. Keep a last confirmed halt separate from
current uncertainty. Omit host names, PIDs, paths, identifiers, account data,
credentials, environment dumps, free-form errors, raw journals and logs.

Synthetic example

```text
class=synthetic revision=e31f44c time=unknown coverage=unknown
freshness=unknown cap=unavailable halt=unknown
reconciliation=unknown reason=CAP_MISSING
```

## Offline acceptance checklist — proposed, unexecuted

### Restart evidence for a mock supervisor

For each case, pair a synthetic supervisor trace through process exit with
an independent read of the same durable fixture by a fresh process after
supervisor restart. Verify exclusive ownership and match the build revision,
scenario and prior generation across both sources before classifying a known
state. Record failed reads explicitly. Use the portable note
allowlist above. For these fixtures also record fixed source labels
(`mock-supervisor`, `mock-store`), a case name from the table, synthetic generation numbers,
and the expected and observed reason codes separately. Never derive the
observed result from the scenario label.

| Case | Required evidence | Expected result after restart |
| --- | --- | --- |
| Clean idle | Normal exit after a committed clean checkpoint. The new reader confirms no unfinished work and an explicitly inactive stop latch. | `CLEAN_IDLE` · remain idle. |
| Recoverable crash | Inject abrupt exit before and after mock intent persistence in separate trials. Require a valid checkpoint, an explicitly inactive latch and respectively no intent or one pending intent. | `CRASH_REVIEW` · preserve any pending intent for one read-only assessment. No replay or automatic resume. |
| Operator halt | Commit the stop before acknowledging it. Inject exit immediately after acknowledgement. The new reader must find the same halt even across session rollover and a healthy supervisor report. | `OPERATOR_HALT` · halt overrides idle or crash. Block new work until explicit authorized clearance. Always discard results from retired generations. |
| Insufficient evidence | Remove or corrupt a record, interrupt the stop write, mismatch generations, expire evidence or introduce a second owner. | `UNKNOWN` · keep admission closed and retain the last confirmed halt separately. Acknowledged stop lost on restart fails the test. |

Fail any mismatched result, missing provenance or private data in a note.
Require zero dispatches, replays and implicit clears in every case. Reject
systemd health alone, a synthetic UI snapshot or the [#265 local stop fence](../docs/specs/Offline-Shadow-Observer-Local-Stop-and-Recovery.md)
as restart proof. That fence ends with the process and has no paper-runner
integration. The [#258 child test](../docs/specs/Shadow-Paper-Runner-Reconciliation-Lockout.md)
only proves rejection of an unresolved reconciliation clear. Passing this
matrix grants no activation authority.

### Remaining checks

- [ ] Reject a second owner, a non-paper endpoint and any automatic confirmation.
- [ ] Match all restart cases above and verify no automatic restart loop.
- [ ] Inject a failed latch, partial drain, pending reconciliation and concurrent
      breaker. Verify no implicit clear after recovery or session rollover.
- [ ] Exercise missing, expired, wrong-window and exhausted caps, unknown holds
      and clock skew. Verify zero dispatches and no invented balance.
- [ ] Seed private canaries in synthetic input and confirm none reach the note.
      Review the runtime deadlines, evidence validity and operator authority
      separately before considering any service change.
