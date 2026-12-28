---
ticket: FLEET-804
issue: 621
scope: Batch 38 offline combined portfolio proof
batch_width: 5
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_materialized: false
---

# Batch 38 protocol

Freeze before reading prices. This is a portfolio test of existing
[Batches 35–37](../research/HYPOTHESIS_LEDGER.md), with no new economic
rule per intake HISTORY and historical(). Keep exactly five initial
allocations in dollars, inclusive of entry costs.

| ID | ETF core | Crypto core | GLD | UUP | BTC five-day |
|---|---:|---:|---:|---:|---:|
| lead_100 |225|225|0|0|0|
| lead_67_glduup_33 |150|150|75|75|0|
| lead_67_btc5_33 |150|150|0|0|150|
| lead_50_glduup_50 |112.50|112.50|112.50|112.50|0|
| equal_three |150|150|75|75|0|

Each account resets with $500 and reserves $50. The last row duplicates
the second by design. A fourth $150 sleeve cannot fit. Never pool unused
bench cash. Keep the frozen lead's LowVol/SPY200, signed variance 28,
55/20 VolCap and InvVol 20 control. Scale its capped dollar targets by
lead budget / $450, retaining its high-water resize rule on the combined
book. Only idle lead surplus may move within that pair. The $450 ceiling
limits committed capital and targets. Held positions may appreciate.

Use ETF sessions in calendar 2022 with earlier closes solely for warmup.
All crypto allocations stay idle then. Reset for 921 UTC opens from
2023-03-05 through 2025-09-10 on each venue, carrying closed ETF marks.
Enter GLD and UUP once at the first available open. Use Batch 36's
ungated flat-trend, new 20-close low and three-interval loss ≥8% for
btc_5. Exit on trend resumption or after five bars. No recycling across
bench sleeves. Charge 5 bp ETF and 25 bp crypto per side times 1, 2, 3.
Require gross $100 ETF or $150 crypto entry after funding fees. Count
unfilled entry signals while flat, once per open per leg, excluding
resizes of held positions. A static leg has one opportunity. A sale
below $10 invalidates settlement. One post-cost latch at equity ≤$425
or drawdown ≥15% blocks reentry. Exit at the next open or final open.

Compute net and drawdown on exact aggregate marks including the starting
$500 peak. Idle percentage is 100 × summed post-trade cash including
reserve / summed equity. Calmar is annual compound return / maximum
drawdown, null at zero drawdown. Use one year for 2022 and 921/365 years
for Train+Val. Project only the fractional power to 30 places by integer
root extraction. Report 12-place decimal displays with exact integer
pairs for the five rational measures. Subtract matched lead metrics
before display. No ranking, optimization, new DSR claim or qualification.

## Scope

- `internal/barbell500/combined_overlay.go` and its test implement the
  accounting, frozen baseline parity, shared latch and fee-floor checks.
- `cmd/gelt-qualify/main.go`, `combined_overlay.go` and its test dispatch
  the operation and verify synthetic outputs and refusals through main.
- This spec, `docs/research/batch38-combined-overlay.{json,md}` and
  `docs/research/HYPOTHESIS_LEDGER.md` retain the evidence.
