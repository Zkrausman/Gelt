---
ticket: FLEET-750
title: Rolling cash-collateralized credit verticals
base: 2ec5e5bef4c030c6b9fc7e2482382a9d4268bbdd
tier: 1
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
options_live_unlock_usd: "2500.00"
evidence: synthetic
---

## Offline replay

`cmd/gelt-shadow-fleet/options_replay.go` accepts rolling credit with
either a single root and spot or keyed spots for one to three roots.
Debit remains the default. Use private absolute paths for the indicative
series and explicit standard 100-share terms described in [FLEET-746](FLEET-746.md).

```sh
gelt-shadow-fleet -op replay-options-snapshots -kind credit -rolling \
  -dir "$SERIES" -contract-terms-file "$TERMS" -cooldown-sessions 1 \
  -roots SPY,QQQ -spots QQQ=101,SPY=100 -cash 250 -fee 0.65 -close-dte 14
```

`internal/options/rolling_credit_replay.go` requires 2–256 consecutive
UTC dates including weekends. Settle at short ask less long bid at or
below the closing threshold (2–44 DTE) or on the final observation.
Before the final date, allocate to IBIT, QQQ and SPY in lexical order
after all closes. Wait at least one full intervening session per closed
root (default one). Select the first funded adjacent 14–45 DTE pair
above the closing threshold. Missing opportunities or insufficient
funds leave the root idle. No eligible pair with valid credit and terms
among otherwise in-window candidates means refusal.

Each child reserves width × 100 plus four fees. Aggregate gross collateral
cannot exceed the lesser of initial cash and $250. Net risk subtracts
open premiums. Free cash plus collateral equals initial cash plus closed
net P&L. Cash plus signed basis equals initial cash plus cumulative realized
P&L, including open entry fees. Adding unrealized P&L gives equity.
A refused session returns only the prior verified marks and counts to
the caller. The CLI emits no receipt.

## Synthetic checks

- `internal/options/rolling_credit_replay_test.go` covers a 2 DTE close,
  re-entry after losses, exact $250 contention, missing original legs,
  invalid terms and a $110 mark on a $100 spread. A refused close
  releases no collateral, even if another root could settle.
- `cmd/gelt-shadow-fleet/options_replay_test.go` verifies two roots over
  five dates. Four closes at $17.40 net each leave $319.60 from $250
  after $10.40 fees. A two-session cooldown leaves $284.80.
- Focused Go tests and race checks for options, shadow fleet and
  architecture passed. No broker fills, owner inventory or trading
  authority are implied.
