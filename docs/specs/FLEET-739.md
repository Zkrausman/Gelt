---
ticket: FLEET-739
title: Rolling indicative options portfolio replay
pillar: C
tier: 1
evidence: synthetic
tier3_locked: true
route: ROUTE_SHADOW_ONLY
options_live_unlock_usd: "2500.00"
---

## Offline replay

```bash
env -i "$bin" -op replay-options-snapshots -rolling -cooldown-sessions 1 \
  -dir "$private/series" -observed-at-file "$private/observed.txt" \
  -roots SPY,QQQ,IBIT -spots SPY=101,QQQ=101,IBIT=101 \
  -cash 250 -fee 0.65 -close-dte 14
```

For one root, use `-root SPY -spot 101` in place of both plural flags.
Omitting `-rolling` or setting it to false preserves single-entry replay.
Only rolling mode accepts a positive `-cooldown-sessions` value. The
default of one leaves one full session idle after each close for that root.

The [private capture and observation rules](FLEET-719.md) apply to all
2–256 consecutive NYSE sessions, including idle sessions. Every held pair
requires fresh quotes for both original symbols through its close. Entries
assume synthetic standard verticals. The separate [verified terms and
liquidity filter](FLEET-725.md) remains exclusive to portfolio replay.
Indicative marks provide no execution evidence or trading authority.

## Selection and accounting

First mark or close all existing pairs at long bid less short ask.
Close on the first observation at or below the threshold (2–44 DTE)
or on the final session. Then scan eligible roots in lexical order,
except on the final session. Retry unfunded roots each session. Use the
lowest affordable natural debit (long ask less short bid) among adjacent
14–45 DTE pairs above the closing threshold. Collector order breaks ties.

Each open pair commits its debit times 100 and four leg fees. Combined
open risk cannot exceed the lesser of initial cash and $250. Cash includes
the two reserved exit fees per open pair. Only free cash can fund entries.
Each mark shows open and newly closed books. The `cycles` map counts
completed pairs per root. Realized P&L already includes fees incurred.
At every mark, cash plus basis equals initial cash plus net realized P&L.
Adding unrealized P&L gives equity.

## Files and synthetic evidence

- `internal/options/rolling_replay.go` and `rolling_replay_test.go` cover
  selection, settlement, cooldowns, reserves and exact conservation.
- `cmd/gelt-shadow-fleet/options_replay.go` and `options_replay_test.go`
  cover dispatch, strict flags, receipt parity and invalid series.
- `docs/specs/FLEET-739.md` records the contract and evidence.

The focused Go tests (`-run Rolling`) exercise a five-session CLI fixture
that closes two SPY cycles with $290 cash from $250 after $5.20 in fees.
The compiled CLI produced byte-identical default and `-rolling=false`
receipts against the base binary. An independent decimal check matched
all 447 marks across three 149-session synthetic runs with starting
balances of $110.125, $250 and $2,500 and a three-session cooldown.
