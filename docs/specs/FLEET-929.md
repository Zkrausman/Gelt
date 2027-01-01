---
ticket: FLEET-929
issue: 865
base: 53fac9cf83789ba6ad2dd926ed6b2121c888a108
scope: Tier 1 offline Batch 53 native USD sweep
batch_width: 4
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_materialized: false
---

# Batch 53 · Native USD sweep

## Preregistered comparison

Freeze four constant hypothetical effective APYs of 0%, 2%, 3.5% and
4.25%. No broker rates, eligibility claims, new price signals, selection
or qualification. Compare each with its own 0% control at 1×, 2× and 3×
the [Batch 51](FLEET-913.md) per-side fees of 5 bp ETF and 25 bp crypto.
Reset $500 for each scenario. Use calendar 2022 with 251 ETF opens and
no coin series, then 2023-03-05 through 2025-09-10 UTC with 921 daily
opens and 632 ETF sessions separately for Coinbase and Alpaca.

Replay the existing Batch 51 idle-cash rule once per window, venue and
fee tier. Share every order, fill, resize, fee, latched $425 or 85% of
peak breaker, next-open exit and terminal liquidation across all rates.
Keep the capped core, SPY gate, signed variance, VolCap, 20-day sizing
control and entry minimums unchanged. Sweep only the two books' idle USD
after each open. Exclude the $50 reserve. Carry the last balance across
closed days, including the weekend before the first 2022 open. No sweep
trade, exit delay, minimum hold, switch cost or interference with reentry.

## Interest and reporting

Accrue after trading for every UTC calendar day, including the final day
and leap day. ACT/365 fixed means an effective annual factor of 1 + APY
over 365 days. The daily factor is its 365th root, not 1 + APY/365
(which would treat the quote as nominal APR). Compound interest daily
on eligible cash plus previously earned interest. At UTC month-end move
the full pending amount to posted credits exactly once after accrual.
No early posting at cutoff. Pending interest earns interest but cannot
fund trades. Posted credits are settled cash held outside the frozen
strategy budgets. Neither balance changes signals, sizing or the breaker.

Use a 365-day growth index starting at one, multiplying by the 40-place
daily factor at 40-place precision. Divide successive 30-place index
marks to obtain each daily multiplier. Reset the index after 365 days.
Round accumulated interest to 30 decimal places per day. No cent rounding.
For a flat $450 at 3.5% the first 365 days must end at exactly $465.75.
Show USD and percentages to 18 places in JSON and six in Markdown.

Economic net and drawdown include pending and posted interest. Settled
net excludes pending. Final settled idle excludes the reserve. Measure
drawdown at the original post-trade observations and Calmar as in Batch
51. Report the original idle ratio including reserve as a control
diagnostic. Compare net in percentage points on initial $500. Nine cash
controls must reproduce Batch 51, including net, drawdown, idle ratio,
Calmar and breaker trips. The earlier −3.71 point result was in Train+Val.
The comparison tests removal of a lockup mechanism, not causal attribution
of the entire historical difference to that mechanism.

## Inputs and files

Use only the three pinned [Batch 39 calendar-first exports](FLEET-809.md#reproduction-and-verification)
from the verified Batch 11 isolated Train+Val roots. Recompute the on-disk
manifest hashes and require `holdout_materialized: false` and the exclusive
cutoff 1757548800 before prices. No access to mixed roots or sealed data.
The command authenticates all three calendar prefixes before prices and
pins all three full files. Only the separately pinned synthetic weekend
fixture is accepted for tests.

- `internal/barbell500/sweep_carry.go` and `sweep_carry_test.go` implement
  the frozen comparison and test daily accrual and statement boundaries.
- `cmd/gelt-qualify/main.go`, `sweep_carry_cmd.go` and
  `sweep_carry_cmd_test.go` isolate the command and test the receipt.
- This spec, `docs/research/batch53-usd-sweep-carry.json`,
  `docs/research/batch53-usd-sweep-carry.md` and
  `docs/research/HYPOTHESIS_LEDGER.md` record the protocol and evidence.

## Reproduction and evidence

The original dispatch base above advanced by disjoint #894 before replay.
The preregistration and implementation were frozen on that integration
base at `94bd3dcaa4c42be59c9038e332e3ef12683f2ddc` and
`ace6090ab6cc5de2d30895cce244cfdbf9eb2b41` before reading prices.
Using Batch 11 header validation, recomputed nested digests matched
all three Batch 39 pins. Each isolated header explicitly excluded holdout
materialization. The 1,288-session macro and both 921-day crypto exports
matched the canonical and calendar-first hashes. Latest timestamp
1757462400 in all three. No bill tape is needed.

From the repository root, stage as in Batch 39, then use the compiled
binary below under the shared Go lock. Add `-markdown` for the table.
An invalid invocation, input, replay or write exits 2.

```sh
go build -p 2 -o "$work/gelt-qualify" ./cmd/gelt-qualify
"$work/gelt-qualify" -usd-sweep-carry-screen \
  -etf-tape "$work"/macro-*.json \
  -coinbase-crypto-tape "$work"/coinbase-*.json \
  -alpaca-crypto-tape "$work"/alpaca-*.json
```

The compiled JSON receipt is 25,436 bytes including LF, SHA-256
`da9db4b9d527376104115be414f7f0d789b2378620a43f3bdf7702b7dcf262fb`.
All nine controls matched Batch 51 at published precision. Independent
decimal checks reconciled all 36 return differences, posted and pending
balances, settled cash and unchanged strategy fees and sides. Annualized
Calmar agreed within 3e-18 from the displayed inputs. The 3.5% assumption
added 3.163120 points at 2× in 2022. See the [ledger](../research/HYPOTHESIS_LEDGER.md)
for limitations. Synthetic tests verify a constant $450, leap-day posting,
a changing cash balance, late cutoff claims, pinned input tampering and
a breaker scenario independent of the historical results.

Run ordinary and race tests for `./internal/barbell500/... ./cmd/gelt-qualify/...`
and `python3 scripts/diff_guard.py "$(git merge-base origin/master HEAD)" HEAD`.
Hosted CI runs the repository-wide gates.
