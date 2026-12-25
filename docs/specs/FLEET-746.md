---
ticket: FLEET-746
title: Cash-collateralized credit vertical replay
base: 3b15b1aba7e88d8f7b7ee73baff36c291d41c6dc
tier: 1
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
options_live_unlock_usd: "2500.00"
evidence: synthetic
---

## Scope

`cmd/gelt-shadow-fleet/options_replay.go` keeps debit as the default.
For a single synthetic credit position, supply private absolute paths
using the existing indicative capture and contract terms formats.

```sh
gelt-shadow-fleet -op replay-options-snapshots -kind credit \
  -dir "$SERIES" -contract-terms-file "$TERMS" \
  -root SPY -spot 100 -cash 250 -fee 0.65 -close-dte 2
```

Each original OCC symbol needs an explicit series-wide terms row with
`"multiplier":"100"`, `"deliverable_shares":"100"` and `"adjusted":false`.
Use 2–256 consecutive UTC dates including weekends for synthetic credit
tapes. The debit session calendar is unchanged. Midnight remains the
default clock. Supply `-observed-at-file` for intraday observations.

## Cash and expiry

`internal/options/credit_vertical.go` sells the lower call or higher put
at bid and buys its adjacent wing at ask for the same root and expiry.
Choose the first eligible pair at 14–45 DTE above the closing threshold.
Reserve strike width × 100 plus all four fees from starting cash.
Net intrinsic risk subtracts entry credit from that gross commitment.
Both must fit the lesser of starting cash and $250. The premium stays
unavailable until close. Cash plus signed basis equals starting cash
plus realized P&L. Adding unrealized P&L gives equity at every mark.

Close at short ask less long bid on the first day at or below the
2–44 DTE threshold or the last observation, whichever comes first.
A broker could liquidate only the short near expiry. Neither a missing
quote nor expiry proves a paired fill. Missing or invalid held quotes
and refused exits leave the last verified book unresolved and suppress
CLI output. A $1.70 short ask and $0.60 wing bid mark at $110. On a
$1 spread the replay refuses that exit and keeps collateral reserved.

## Synthetic evidence

`internal/options/credit_vertical_test.go` and
`cmd/gelt-shadow-fleet/options_replay_test.go` cover both directions,
strict flags, original legs, date gaps, funding boundaries and forced
closes. A $1 spread with $30 credit and four $0.65 fees reserves $102.60,
risks $72.60 net and realizes $17.40 after a $10 natural close.
No broker, fill, qualification or owner inventory evidence is implied.
