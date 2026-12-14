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

- [ ] Reject a second owner, a non-paper endpoint and any automatic confirmation.
- [ ] Simulate a crash before and after intent persistence in separate processes.
      Verify no replay, no restart loop and a halt on absent or corrupt evidence.
- [ ] Inject a failed latch, partial drain, pending reconciliation and concurrent
      breaker. Verify no implicit clear after recovery or session rollover.
- [ ] Exercise missing, expired, wrong-window and exhausted caps, unknown holds
      and clock skew. Verify zero dispatches and no invented balance.
- [ ] Seed private canaries in synthetic input and confirm none reach the note.
      Review the runtime deadlines, evidence validity and operator authority
      separately before considering any service change.
