---
ticket: FLEET-851
issue: 715
scope: Tier 1 offline crypto turnover screen
batch_width: 4
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_materialized: false
---

# Batch 49 preregistration

Freeze four rules before accessing any prices. Change only voluntary spot
turnover in the [Batch 48 capped-core control](FLEET-845.md). Batch 39
tested ETF rotation, Batch 42 changed crypto signals and Batch 44 changed
entry size. This screen changes neither signals nor desired budgets.

| Rule | Voluntary crypto action |
|---|---|
| control_capped_core | Execute the frozen strategy. |
| min_hold_5d | Defer changes until five UTC calendar days after acquisition. |
| min_hold_10d | Defer changes until ten UTC calendar days after acquisition. |
| deadband_25pct | Require a relative position-weight change of at least 25%. |

Start the clock at actual acquisition. A resize never resets it. Permit
entries from cash immediately. Count an asset replacement as a complete
exit of the incumbent weight, but never generate an extra challenger.
The frozen breakout retains the held coin until a defensive exit, so
direct rotations may be absent. For a same-coin resize compare absolute
change in funded units with one quarter of current units. Both weights
use the same opening price and pre-trade account equity, which cancel.
Apply this test after the existing dollar bands, entry floors, transfers
and fees determine the executable size. A blocked trade leaves the coin
units unchanged. Recompute from current evidence at the next open.

Exit immediately on a failed signed-variance gate, breakout exit, or
terminal open. Latch at equity at or below $425 or 85% of peak, testing
both opening marks and projected post-fee equity before committing.
Flatten each sleeve at its first available open and prohibit reentry.
Retain the $50 reserve, $225 starting sleeves, ETF ceiling, SPY defense,
20-session InvVol sizing reference, signed variance 28 and VolCap 55/20.
Use 5 bp per ETF side and 25 bp per crypto side times 1, 2 and 3.
Require exact parity with the existing control at every venue and cost.

Use only the [Batch 39 pinned inputs](FLEET-809.md#reproduction-and-verification).
Check all headers before payloads and reject any timestamp at or beyond
1757548800 UTC. Both crypto calendars begin 2023-03-05. Report 2022
crypto stress as unavailable. Show only the frozen ETF reference for
calendar 2022 with $275 idle, separately from the six matched comparisons
per challenger over 921 daily opens through 2025-09-10. Reset each account
to $500. Never infer a crypto result from an idle sleeve.

Report exact account net and peak drawdown percentages, annualized
Calmar under Batch 48 conventions, crypto switches including cash,
same-coin resizes, crypto and total fee dollars, breaker latches and
differences against the matched control. Compare signs of net and DD
deltas across venues at each stress, with ties matching only ties.
Require fewer crypto trades, lower crypto fees, higher net, no deeper
DD and no trips on all six comparisons for consistent improvement.
Record ties and tradeoffs. No optimization, qualification or promotion.

## Scope

- `internal/barbell500/crypto_deadband.go` and `crypto_deadband_test.go`
  implement and test the fixed four-rule comparison.
- `cmd/gelt-qualify/main.go`, `batch49_cmd.go` and `batch49_cmd_test.go`
  isolate invocation, refusal and rendering.
- `docs/research/batch49-crypto-deadband.{json,md}` and
  `docs/research/HYPOTHESIS_LEDGER.md` record results and evidence limits.
- `docs/specs/FLEET-851.md` records the protocol and verification.
