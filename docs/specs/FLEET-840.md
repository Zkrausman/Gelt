---
ticket: FLEET-840
issue: 690
base: a87e3a691ff99091ffc74697be1034ad0112fd9d
scope: Tier 1 offline ETF drawdown scaling
batch_width: 4
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_materialized: false
---

# Batch 46 preregistration

Freeze the [Batch 45 non-ER capped core](FLEET-836.md) and three ETF
drawdown thresholds of 4%, 6% and 8%. Unlike [Batch 24](../research/batch24-dd-throttle.md),
trim a continuing holding on crossing and leave crypto signals unchanged.
No additional trials or tuning. Use the existing daily LowVol winner.
QQQ, SMH and XLE require SPY strictly above its prior 200-close mean.
GLD and TLT remain eligible. Empty targets exit immediately.

Each window and cost starts at $500 with $50 reserved and $225
per sleeve. Retain capped InvVol 20 with the $225 ETF ceiling and
the frozen signed variance 28 and VolCap 55/20 rules. Apply 5 bp per
ETF side and 25 bp per crypto side times 1, 2 and 3. The $425 and
15% account breakers preempt trades including projected fee breaches.
Latch and liquidate at the first available open. End flat. Reject
any zero-episode replay differing from the frozen bear or combined
control on marks at finish, maximum DD, trades, fees or breaker history.

At each ETF open let E equal actual units times open plus ETF cash,
net of prior costs. H starts at $225 and tracks the maximum settled
post-cost ETF mark, including its cash. Enter reduced mode once when
100 E ≤ (100 − threshold) H. Use exact money.Decimal throughout.
Do not reset on a sale or substitute the equal-book sizing reference.
Ordinary InvVol transfers affect actual equity. During an episode
and its recovery open, segregate the books so released funds earn
0% in the ETF book and cannot fund crypto or change the reserve.

Enforce $112.50 gross at every reduced open, including rotations.
Use the existing gross target executor, selling at least $10 when
trimming. Require $100 gross for buys including additions. An
unfunded entry stays in cash. Recovery requires an actual holding,
a strict new sleeve high surviving projected fees and prior SPY
strictly above its 200-session mean. Reopen the $225 ceiling subject
to frozen InvVol limits. A high during weak SPY still raises H.
Flat cash cannot manufacture a new peak. Count transitions into
reduced mode separately from trims, restores and refused entries.

Use the [Batch 39 calendar-first exports](FLEET-809.md#reproduction-and-verification)
from the three Batch 11 authenticated, physically cropped roots only.
Check all calendars before decoding prices, full hashes and strict
UTC cutoff 1757548800. Score ETF-only 2022 with $275 idle and reset
for 2023-03-05 through 2025-09-10 on each venue. Earlier ETF closes
provide warmup. Use Batch 45 net, DD and annualized Calmar conventions
and match exact net and DD delta signs by cost and rule. Ties agree
only with ties. Shared ETF history precludes independent replication.

## Files and reproduction

- `internal/barbell500/dd_scale.go` and `dd_scale_test.go` implement
  the screen and synthetic preflight.
- `cmd/gelt-qualify/main.go`, `batch46_cmd.go` and `batch46_cmd_test.go`
  dispatch and verify the private three-tape CLI.
- `docs/research/batch46-dd-scale.{json,md}` record the outputs.
  This protocol and evidence live in `docs/specs/FLEET-840.md`.

Append `-markdown` to produce the summary instead of exact JSON.

```sh
go run ./cmd/gelt-qualify -batch46-dd-scale \
  -etf-tape "$macro" -coinbase-crypto-tape "$coinbase" \
  -alpaca-crypto-tape "$alpaca"
```

## Synthetic preflight

Before price access, nine focused tests passed. At a $240 peak and
$225.60 mark the 6% rule sold $113.10 of a continuing ETF. It held
$112.50 gross and $113.04345 cash after a $0.05655 fee. Crypto kept
$225 despite a $300 limit. Tests covered a later resize, a buy just
below and exactly at the funded floor, idle cash, post-fee recovery,
SPY equality, breaker priority, zero-step parity,
calendar rejection, CLI refusal and exact rendering.

## Empirical results

Commit `90f0a677b08e8d2ce6e9282b7aacc810ad888629` froze the protocol
before price access. All manifest and export pins matched [Batch 45](FLEET-836.md#evidence).
The maximum timestamp was 1757462400 on each tape. The compiled CLI
produced [36 exact rows](../research/batch46-dd-scale.json), SHA-256
`7c7f7401e665a3ae7acf8fa5c3cbfdc901b5eba50578f58929c0dec64cc0e007`.

Reject all three variants as improvements. All 18 Train+Val alternatives
saved ETF fees but lost net and Calmar and deepened DD. Within each
venue and fee tier the three outcomes were identical. At 2×, net fell
13.407597 points on Coinbase and 12.353216 on Alpaca. DD rose 0.188418
and 0.287847 points. Each reduced account recorded one episode, 37 trims
and no restoration. Both venue directions agreed in all nine pairs.
These are shared observations. Sleeve drawdown includes the effect of
ordinary capital transfers, so it cannot isolate market losses alone.

In 2022 the 4% and 6% rules each stepped down once without recovery.
At 2× both lost 2.217354 net points while reducing DD 0.117450 points.
The 8% rule never triggered and exactly tied control at each cost.
No floor refusals or breaker trips occurred. No selection or qualification.

All nine controls matched Batch 45 exactly. Independent Fraction checks
reproduced the 12 bear accounts' net, DD, ETF fees, switches, rotations,
episodes, restores and trims. Across both windows, all 252 deltas matched
exactly and 100-digit Decimal Calmar checks agreed within 1e−26.
