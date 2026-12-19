---
type: Specification
title: FLEET-488 BTC paper rollback and one-shot adapter
status: offline-tested-candidate
execution_enabled: false
hosted_proof: unavailable
---

# One-intent rollback rehearsal

This is the offline portion of FLEET-488. Hosted proof remains **NOT
PROVED**. No argument selects a broker, credential, real account, price,
release or input file. With no arguments the command refuses. The only
accepted argument runs a disposable synthetic case from the repository root.

```sh
GOPROXY=off go run ./cmd/gelt-paper-rollback-fixture --synthetic
GOPROXY=off go test -race -p 2 -count=1 ./cmd/gelt-paper-rollback-fixture
```

## Synthetic contract

- `proof.go` binds one synthetic session and release to the exact origin
  `https://paper-api.alpaca.markets`, a single account, an owner approval
  digest and a distinct rollback identity. The fixture requires a complete,
  flat active USD baseline, no open orders, exclusive custody, independent
  rollback availability, trusted UTC and supervision at both admission
  checks. These are injected facts. The fixed interval is half-open and
  lasts 24 hours. The fixture permits only a BTC/USD GTC limit buy. The
  test price, 1.00 BTC quantity, 50-cent fee maximum and 10,050-cent
  full-fill reservation have no operational meaning.
- `journal.go` uses immediate SQLite transactions, one connection per
  session and full synchronization. One durable slot holds the manifest
  binding, stable 45-character client ID, payload digest, worst-case cash
  reservation and UTC admission time. A connection-local grant dies with
  the worker. A distinct commit consumes it and records the sole simulated
  dispatch before fake acceptance. Stop serializes against this commit.
  Expiry, clock reversal, supervision loss or invalid preflight blocks
  dispatch. A new reader fences the previous worker before recovery.
  A crash before reservation commit leaves no intent or dispatch.
  A committed reservation without acceptance remains unresolved.
  A transient miss never causes resubmission. No database transaction
  spans network I/O because this fixture has no network transport.
- `main.go` closes the synthetic runner before the owner session starts.
  The simulated cancel records only the known matching open order ID and
  a 204 acknowledgement. It cannot release funds. Reconciliation performs
  original-client-ID lookup and checks the full account open-order page
  chain, order binding, cumulative fills, distinct execution IDs, fees,
  cash and BTC position. A separate pure check can evaluate the same
  manifest and complete snapshot without the runner database. The emitted
  `OwnerEvidence` contains the synthetic manifest, targeted acknowledgement,
  terminal snapshot, execution details and both all-asset order pages.
  Verify the original client and broker IDs, empty order lists, distinct
  execution sum, fees and cash directly from this packet. Identical
  executions count once. Consistent older observations cannot replace
  later fills. Missing or contradictory evidence confers no release.
  A local stop, an expired session and a pending cancel leave GTC risk.
  No flatten or account-wide cancellation exists.
- The frozen example starts at 20,000 synthetic USD cents. After the 204
  it retains 0.40 BTC filled and 0.60 pending. A late 0.10 fill leaves
  0.50 pending. A complete terminal cancellation releases only the
  remaining 0.50. The owner still holds 0.50 BTC, with 14,995 cents cash
  and 5 cents of fees. The receipt uses hundredths of BTC and integer
  cents. Other precisions, fee assets and unrelated activity require
  separate reconciliation.

## Verification and outstanding authority

`rollback_test.go` covers preflight refusal, process death before and
after commit, lost acknowledgement, original ID recovery, stale worker
Stop, session expiry, incomplete pages, duplicate and reordered executions,
cash and fee mismatch, terminal zero-fill and full-fill cases. Local
ordinary and race tests passed with 58 named tests and subtests. Scoped
vet, lint and build passed. In an isolated network namespace the compiled
fixture returned 0 for the synthetic case and 1 without arguments or
with an unsupported argument. No network call was observed.

The options order adapter restricts orders to options. The observer is
GET-only. Neither changes here. The fake broker and runner have separate
tables in one trusted disposable store. Hashes detect inconsistent local
records but cannot authenticate external evidence or prevent wholesale
rollback. No signed operational authorization, hosted sender, independently
credentialed owner tool or broker receipt is supplied.

Before any separately approved paper action, review the actual BTC
adapter, account and release binding, supported precision, fee bounds,
trusted clock and durable custody. Independently prove the owner can
fence the runner, enumerate all account orders and reconcile complete
activity, cash, fees and positions. Require exact targeted cancellation
authority and persistent residual tracking before the one-intent attempt.
If unavailable, keep admission closed. No operational paper validation,
Stage 2, paid model or real-money action is authorized by this fixture.

## Opt-in Linux adapter

The separate `cmd/gelt-btc-paper` command has an operational paper
transport behind the `gelt_btc_paper` build tag. Execution remains off by
default. This specification grants no account access or order permission.
There is no daemon, automatic invocation, model call, observer change or
connection to strategy admission. The synthetic fixture above uses
different precision and fees. Its state cannot authorize this tool.

The reviewed release must come from a clean Linux build of the approved
commit. Retain the original binary for recovery.

```sh
go build -tags=gelt_btc_paper -o gelt-btc-paper ./cmd/gelt-btc-paper
sha256sum gelt-btc-paper
./gelt-btc-paper --help
```

### Owner procedure after separate approval

Use one trusted non-root OS account on one machine with a durable local
home, reliable UTC clock and exclusive custody of the paper account.
Check the approved release digest independently. Confirm the exact paper
account UUID, active USD cash, no positions or outstanding orders, no
unposted activity, BTC/USD permission, quantity and tick precision, limit
price, worst fee allowance and maximum total. Keep an independent owner
session and the paper console available to locate and cancel the exact
order if the tool fails. Verify these permissions before admission.
The CLI cannot prove sole custody, the fee schedule or cancel permissions
from a successful account read.

For each authenticated action supply only the existing dedicated paper
key ID and secret as two lines through a private owner-controlled pipe
to stdin, then close it. Never paste secrets into chat, arguments, logs
or shell history. No credential discovery, endpoint choice, proxy,
redirect or retry is available. Keep arguments, state and output private.
The only API origin is `https://paper-api.alpaca.markets`.

1. After read approval use `--prepare ACCOUNT BINARY_SHA256 END_UTC BTC_QTY LIMIT_USD MAX_FEE_USD CAP_USD BASELINE_CASH`.
   Use positive plain decimals and a future RFC3339 UTC Z deadline at
   most 24 hours from preparation. Quantity times limit plus maximum
   fee must fit the cap and the cap must fit verified cash. Retain the
   returned Approval digest and ClientID privately.
2. From the independent session use `--verify-rollback APPROVAL` to
   repeat the account and flat baseline checks and acknowledge readiness.
   Approval binds the plan including the running executable hash. Local
   custody authenticates the operator. A digest alone proves no authority.
3. Only with explicit approval for those exact terms use
   `--submit-once APPROVAL`. This repeats preflight and reserves the
   entire cap and original client ID durably before the only possible
   BTC/USD GTC limit buy. Never resubmit, even after an error or crash.
4. Use `--stop` without credentials to latch Stop. Both `--inspect APPROVAL`
   and `--cancel APPROVAL BROKER_ID` latch Stop first and work after
   expiry. Inspect looks up the original client ID. Cancel requires the
   exact matching broker UUID and can attempt a single targeted DELETE.
   Inspect again until reconciled. On uncertainty preserve the hold and
   check the original order in the authorized paper console. Never
   flatten, cancel unrelated orders or start another attempt.

### Boundaries and completion evidence

The fixed OS-home directory `.gelt-btc-paper-once` holds a permanent
single slot. Never remove, restore, edit or bypass it. Local file locking,
exclusive creation and file/directory sync protect cooperating processes.
Stop and the final dispatch grant serialize locally. UTC or elapsed boot
time reaching the deadline, a changed boot or a clock before preparation
vetoes admission. No lock spans HTTP. Stop cannot recall a granted request.
A GTC order can survive exit, Stop and expiry. This requires attended
owner follow-up. An ambiguous acknowledgement or missing lookup always
retains the reservation.

Cancel acknowledgement and pending cancellation leave Hold true.
Terminal reconciliation requires stable matching order evidence, an empty
account-wide open-order query before and after, complete activity since
preparation (up to eight pages of 100 with a short final page), unique
matching executions, exact USD cash and net BTC position. Positive fills
require BTC fee evidence within the allowance valued at the limit. Delayed
fees, unrelated activity, inconsistent precision or incomplete evidence
keep reconciliation pending. Hold false on a reconciled inspection only
resolves outstanding order uncertainty. ResidualBTC remains owned and
the slot stays consumed. See Alpaca's [crypto orders](https://docs.alpaca.markets/docs/crypto-trading),
[activities](https://docs.alpaca.markets/docs/account-activities) and
[crypto fees](https://docs.alpaca.markets/docs/crypto-fees).

The adapter separates CLI and credential intake (`main_linux.go`), paper
HTTP (`api_linux.go`), durable state (`state_linux.go`), command transitions
(`runner_linux.go`) and terminal accounting (`reconcile_linux.go`).
`paper_linux_test.go` passed locally under
`go test -race -p 2 -tags=gelt_btc_paper ./cmd/gelt-btc-paper` with
injected transport only. Coverage includes concurrent admission, process
death after acceptance, lost acknowledgement, Stop, expiry, wrong account,
redirect refusal, late fill after cancel and missing fees. Review found four issues.
A failed Stop lookup now refuses acknowledgement. A reduced cumulative fill or a higher
fill after a terminal snapshot records a permanent conflict, including on
the confirming lookup or in executions. Each validated activity ID and
its economics now persist across incomplete scans. Cold inspection must
include every previously seen fill and fee unchanged. A second broker
UUID for the same client intent permanently blocks release even if the
original UUID returns. This identity check precedes validation of order
terms on submission and both lookups. A contradictory quantity or limit,
or a reported fill on an invalid response for the same identity, also
preserves the hold. The same applies to invalid required order fields, ambiguous activity or open-order IDs,
an invalid activity on the exclusive account, including a reassigned
execution ID, or the terminal intent appearing in the
open list by either identifier. Invalid rows fail the page without
discarding matching executions later in the same response. Tests include a separate clean zero-fill rejection
and equivalent decimal formatting. Tagged lint
passed. `.github/workflows/ci.yml` adds this offline race test only.
Independent review and hosted verification remain separate gates. No
paper account, credential, order, cancellation or hosted fee behavior
was tested against a provider.

## Submission diagnostics

The original generic failure contains no recoverable POST status. A
later missing lookup cannot distinguish refusal from lost acknowledgement.
Do not retry, cancel without an exact target or release a reservation based
on a diagnostic, a timeout or an empty history.

Only a failed `--submit-once` invocation gets the following bounded stderr
categories. Every such failure still exits 1. The category describes only
the current invocation.

- `before_post` covers local gates, baseline read failure and final grant
  refusal before handing the order to the transport. Earlier attempts
  may still be unresolved.
- `no_response` means transport failure or no usable response.
- `http_status=N` reports a non-200 POST response. Only HTTP 422 with
  literal numeric code 42210000 and HTTP 403 with 40310000 may also emit
  `provider_code=N`. Missing, duplicate, nonnumeric, unknown, truncated or
  oversized codes leave the status alone. No reason text is forwarded.
- `response_invalid` covers response integrity, media or JSON failures.
  `response_binding` covers valid JSON that fails required order checks
  or durable binding. Neither resolves acceptance.
- `output_unavailable` covers a failed receipt write.

In `cmd/gelt-btc-paper`, `api_linux.go` and `diagnostic_linux.go`
limit error JSON inspection to 8 KiB plus one overflow byte under the
existing request deadline. `runner_linux.go` retains the original order
validation and conflict writes before categorization. `main_linux.go`
emits only fixed categories and the selected numbers on failure. No
state format, success receipt, endpoint or admission rule changes.

Focused offline tests in `diagnostic_linux_test.go` passed with injected
responses for status/code combinations, ignored metadata, malformed
and unbound success responses, transport ambiguity, Stop, redaction,
reservation retention and no repeat POST. Run with
`go test -p 2 -race -tags=gelt_btc_paper ./cmd/gelt-btc-paper`.
No hosted request or recovery attempt forms part of this verification.

## FLEET-467 successor admission interlock

`cmd/gelt-btc-paper/headless_linux.go` adds a private guard for a future
executor. The private session calls it. The observer remains
read-only and the paper CLI has no successor mode. The guard accepts
already qualified BTC closes, recomputes strict BRK150 and checks the
seed and signal sessions, known-at interval and original plan lifetime.
It requires the previous pinned plan and matching account under the
original journal lock. A stopped, never-dispatched predecessor must
have no conflicting broker evidence. Earlier intents block after a 404,
key change or restart. The only exception is the independently reconciled
zero-fill handoff below.

Before checking the predecessor or handing off, the successor journal
permanently consumes the first qualified CASH or LONG decision as a digest
binding the plan, predecessor, timing and daily inputs. Losing the worker
before intent commit forfeits the opportunity. The bounded runner rechecks
time through the existing final grant and preserves Stop and original-ID
recovery. Tests inject two disposable journals and fake HTTP. They cover
an earlier ambiguous acceptance, missing lookup, revised signal after
interruption, incomplete inputs, tie, expiry, Stop and a clean predecessor
with one simulated POST and original-ID recovery.

```sh
go test -race -p 2 -tags gelt_btc_paper -run TestHeadless ./cmd/gelt-btc-paper
```

The focused tests passed offline. No owner state was opened. An actual
executor still needs a fixed trusted predecessor and single successor
location, a qualified input handoff and independently reconciled prior
exposure. No operational admission follows from a synthetic clean case.

## FLEET-467 offline session integration

In `cmd/gelt-btc-paper/session_linux.go`, `paperSession.advance` loads the
pinned successor plan and gives any existing intent priority over a new
decision. With no intent it accepts the collector's typed BTC daily seed
and signal, checks receipt chronology and acceptance times, then calls
the one-decision guard and the bounded paper runner. The input contract
requires already qualified native BTC/USD windows. ETH remains outside
the decision. `headless_linux.go` also records Stop if expiry wins while
waiting for the decision lock. Workers need independently opened journal
handles. Without the handoff below, a predecessor intent blocks.

Recovery uses the original client ID through the existing inspection
procedure without cancellation. A missing lookup keeps the hold. Only
a reconciled terminal zero-fill result clears the session hold. Even then
the intent remains consumed. A canceled partial fill retains the residual.

The private transport interface has only a test implementation. No command
or observer selects this session. No key, account lookup, model client,
paid admission, runtime journal selection or new operational route was
added. The caller still needs trusted journal locations, reviewed input
wiring and a separate operational decision before any runtime use.

`session_linux_test.go` exercises the entry point with disposable journals.
`paper_linux_test.go` checks the activity query against each fixture's
actual start. Focused cases passed for extra metadata, restart, absent
lookup, a stopped predecessor with unresolved intent, a revised CASH
decision, expiry, Stop during preflight and terminal zero and partial fills.

```sh
go test -race -p 2 -tags gelt_btc_paper -run TestPaperSession ./cmd/gelt-btc-paper
```

## FLEET-467 operator entry under offline injection

In `cmd/gelt-btc-paper/main_linux.go`, the reserved arguments
`--headless-paper` and `--headless-paper-stop` refuse before owner lookup,
stdin or credentials. The binary supplies no operator binding. Neither
argument launches a service or operates the existing one-shot command.

`operator_linux.go` accepts a private binding only in injected tests. It
opens the existing predecessor and successor directories under one pinned
root with independent handles and no creation or link following. Stop
needs only the successor. Admission requires the pinned plan and release,
qualified native windows and a clean journal pair. Existing trading records veto a new
grant except for the verified predecessor history described below. The existing
session remains the sole decision and intent writer. Only status and hold
are returned. On restart an intent takes the original-ID inspection path
without requiring another daily read or the predecessor directory.
No pasted verdict, endpoint, journal path or override flag is accepted.

`operator_linux_test.go` exercises the entry with disposable journals and
the fixed-origin fake. `paper_linux_test.go` checks the durable successor
intent at simulated POST. Focused race tests passed for missing approval,
a predecessor 404, orphaned evidence, Stop and 24-hour expiry during
preflight, benign metadata, partial fills and recovery without resubmission.
Both reserved arguments exited 1 in the unbound binary. No operational
source, account, journal or activation was used or approved by these tests.

```sh
go test -race -p 2 -tags gelt_btc_paper -run TestOperator ./cmd/gelt-btc-paper
```

## FLEET-488 stopped predecessor with terminal zero fills

In `cmd/gelt-btc-paper/predecessor_linux.go`, an independent injected
inspection uses the existing original-client-ID rollback path with no
cancel target. It requires an already stopped matching intent. Only a
confirmed canceled, expired or rejected order with zero fills, no open
orders, no activities, fees or positions and unchanged cash can produce
a private in-memory handoff. It binds the journal identity, both plan
approvals, original client and broker IDs and terminal status. The plans
bind account, release and economics. A new process must inspect again if
the successor has no intent. No flag, support message, serialized receipt,
404 or cancellation response can supply this result.

The inspection may append observations through the existing journal
protocol. The successor never changes the predecessor. The original
intent and Stop remain permanent. `operator_linux.go` and `session_linux.go`
pass the typed evidence to `headless_linux.go`. The one-decision gate and
the final local grant in `runner_linux.go` recheck the original records.
The final grant locks the predecessor before the successor and releases
both before transport. A later conflict or execution vetoes dispatch.
Neither the standalone command nor the observer gains a new runtime mode.

`predecessor_linux_test.go` uses the disposable session and paper fixtures
in `session_linux_test.go` and `paper_linux_test.go`. Through-entry tests passed
for all three zero-fill terminal states, one simulated POST, lost-ack
recovery by original ID, prior 404, cancellation pending, fills, cash or
position mismatch, wrong identity, late conflicts, Stop and expiry.
These synthetic receipts provide no evidence about an actual account.
The outstanding real intent remains unresolved.

```sh
go test -race -p 2 -tags gelt_btc_paper -run 'TestPrior(ZeroEntry|Refusal)' ./cmd/gelt-btc-paper
```

## Durable diagnostics for future submissions

In `cmd/gelt-btc-paper/runner_linux.go`, only the invocation that durably
created the intent may write `post-outcome` in the private journal.
`diagnostic_linux.go` uses the existing exclusive, synced, mode-0600
writer. The record has a fixed phase, HTTP status when received, and
only the two status/code pairs specified above. No headers, correlation
IDs, response text, payloads, credentials or account identifiers are
copied. A header value cannot establish its own provenance.

The phase is `before_post` after a committed intent but before transport,
`no_response` on ambiguous transport failure, `http_status` for a non-200
response, `response_invalid` for invalid response data, `response_binding`
for failed order validation or binding, or `response_bound` after the
response binds to the requested order. None establishes settlement.
A failed record write returns `outcome_unavailable` and leaves the intent
consumed. Preflight refusals without an intent create no record.
A crash before persistence can leave no usable record. Never infer
non-acceptance from absence. Replays and inspections cannot backfill it.

`diagnostic_linux_test.go` checks the exact reopened record for synthetic
HTTP errors, unknown metadata, timeouts, malformed or unbound success,
successful binding, post-intent expiry and a forced persistence failure.
All retained the original intent and prevented a second POST. Private
loopback HTTP/1 TLS checks matched the serialized order fields on the
earlier adapter and this revision for simulated 200 and 422 responses.
No historical failure category was recovered. No retry is authorized.
