---
ticket: FLEET-550
scope: offline spot portfolio decisions
activation: false
---

# Exact portfolio governor

The only files are `pkg/risk/governor.go`, `pkg/risk/governor_test.go` and
`docs/specs/FLEET-550.md`. Legacy risk APIs stay independent.

## Contract

Use one in-memory Governor per portfolio. Supply immutable, complete
snapshots with an evaluation clock, sequential market bar index, current
day opening equity and rolling peak including the current mark. The caller
owns these observations. The governor rejects time or bar regression and
requires a later timestamp for an increased index. Each observation is
independent of unfilled proposals. There is no reservation, persistence,
execution, fee or slippage model. Refresh positions before sizing another
trade. No broker, service, credentials or runtime integration.

The spot universe is BTC/USD and ETH/USD in one correlated cluster, with
SOL/USD outside it. Other symbols and aliases fail closed. BTC inventory
must include the owner's 0.000207247 BTC or a higher configured floor.
Zero policy floor selects the default. Cash plus marked quantities must
equal positive equity exactly. All amounts and limits use money.Decimal.
Reserve is absolute USD. Zero weight bars new exposure. A buy may use
only the smallest remaining asset, cluster, gross and cash allowance,
divided by the mark without rounding. Existing breaches block buys.

Loss strictly above either basis-point limit trips the breaker. Each
breach restarts cooldown. Only a valid portfolio within all limits can
recover once the configured bar distance has elapsed. Both PostClose and
PreTrade observe losses. Only positive sales within holdings and above
or exactly at the floor may reduce exposure through a breaker or cap
breach. Invalid snapshots always block. Stress is read-only and applies
the same percentage drop to every asset. Unchanged cash must cover the
reserve. Drawdown uses unshocked current equity.

## Offline evidence

`go test -p 2 ./pkg/risk/...` passed with synthetic fixtures. Tests cover
65% requested to 50% approved BTC weight at a recurring exact quantity,
floor equality and a 1e-20 BTC violation, 310 bp versus 300 bp, stale
sales at 3601 seconds, rolling loss, repeated bars and unhealthy recovery.
For 20% cash, the three shocks give 0.84, 0.68 and 0.52 equity from 1,
ending at 4800 bp drawdown. These tests grant no trading authority.
