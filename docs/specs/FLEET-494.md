---
type: Specification
title: FLEET-494 BRK150 paper market IOC binding
status: injected-fixtures
execution_enabled: false
hosted_proof: unavailable
---

# BRK150 decision to paper intent

The command accepts one internal invocation of `--brk150-paper`. The installed
entry supplies no binding and refuses. No flags or environment values provide
a signal, URL, side, quantity, release or credentials. The only network
transport allowed beside private test replay constructs the existing fixed
HTTPS paper transport and verifies the running binary digest. No model
dispatch, service, manual UI or launch approval is involved.

## Input and journal contract

A supervisor supplies a pinned private root, fresh session journal, immutable
`market-run` record and its independently approved digest. The record binds
account, release, POST route, UTC start, boot epoch and elapsed clock to an
expiry within 24 hours. Legacy limit plans cannot authorize a market order.
Historical one-shot and manual journals are neither read nor changed. The
inventory provider must reconcile any new uncertain intent before reporting
settled net strategy BTC and available broker BTC for this run. It must
reserve exclusive account mutation authority through outcome persistence
and refuse if exclusivity cannot be guaranteed. The adapter refreshes both
quantities after broker preflight and refuses a changed order or breached
floor. The reservation does not block Stop. Fixtures simulate this contract.
A production reservation provider is outside this change.

The existing typed native input gate and BRK150 comparator consume 150 prior
daily closes and one decision close. The collector owns continuity. The
decision window starts 30 seconds after UTC midnight and excludes second
120. Invalid, absent and late input returns NO_DECISION without submitting.
A timely close above the maximum targets LONG. A tie or lower targets CASH.
A flat LONG buys USD 10.00. A non-flat CASH sells only the exact settled
strategy quantity. Other settled targets consume the decision without an
order. Available BTC must cover both managed BTC and the owner floor of
0.000207247 BTC. Any open order vetoes submission.

Before the sole market IOC POST, the session exclusively creates and syncs
the decision digest and intent, including approval, input digest, signal end,
known-at receipt, decision, route and exact payload with stable client ID.
The transport rechecks the pinned run, intent, Stop, conflict, expiry and
cutoff under the same lock as Stop. It releases the lock before network I/O.
Stop after the grant cannot recall an in-flight order.

A restart with an intent verifies the account and queries only that original
client ID, even after Stop or expiry. A 404, lost reply or refusal never
permits replacement. Required order fields bind to the intent and existing
monotonic observations. Terminal reconciliation and release remain external.
The command never clears a hold based on an HTTP response alone.

## Evidence and changed files

Public output contains only Decision, Phase and Hold. Phases are no_order,
halt, before_post, no_response, invalid_response, http_error, bound and
lookup. A nonzero exit requires inspection. Private post-outcome stores phase,
HTTP status when observed, bounded request ID and numeric provider code when
safe, plus a recognized reason or redacted marker. No raw response or
credential is logged. Lookup never overwrites the POST outcome.

Under `cmd/gelt-btc-paper/`, main and operator dispatch the injected command.
The api, state, session and headless Linux files share account, clock and
typed input checks. The market and market_response Linux files implement
admission, wire binding, diagnostics and recovery. The market Linux tests
exercise sessionEntry with disposable journals and synthetic broker replies.

Linux verification uses Go 1.26.12, a process-local private test umask and
explicit worktree Git metadata. Tagged race tests cover concurrent admission,
revisions, cash versus gaps, pooled inventory, open orders, Stop and cutoff
at grant, lost acknowledgement, 404, duplicate broker identity and sanitized
refusal. Tagged vet, build and patch lint passed. The compiled unbound command
refused with exit 1. Repository vet, build, patch lint and text-mode
govulncheck passed. The PR records exact revision, full race result and the
single independent Sol review. No hosted order or service was exercised.
