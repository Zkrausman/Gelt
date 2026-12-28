---
ticket: FLEET-797
issue: https://github.com/Zkrausman/Gelt/issues/604
base: 8c1f7adbf1be28379fd5f3b9f9a84dd624b999c3
scope: Tier 1 offline Batch 37 crisis-convexity screen
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_materialized: false
batch_width: 6
---

# Batch 37 preregistration

Reserve six static, unlevered defensive allocations before reading prices.
The four single-fund controls are GLD (gold), SHY (short Treasuries),
IEF (intermediate Treasuries) and UUP (dollar exposure). The two equal
initial splits are GLD/SHY for lower duration and GLD/UUP for dollar
strength during stress. They drift without rebalancing. A four-way split
would violate the $100 ETF floor. No optimization, timing signal, ranking,
selection or changes to the frozen lead.

Batches 11, 12 and 14 used conditional defensive rotation including GLD
and TLT. Batch 25 timed bonds with an equity cross. The intake HISTORY
and historical() registry also cover ETF momentum. These six exposures
test unconditional protection from the first open, without a trigger,
return lookback or new parameters. They make no claim of option convexity.

Each independent $500 account allocates $225 including fees and keeps
$275 idle. Buy once at the first available open. Charge 5 bp per ETF side
at 1× and 10 bp at 2×. Mark after costs and latch at equity ≤ $425 or
drawdown ≥ 15% from the running peak including initial capital. Sell on
the next available open after a breach or the last open, whichever comes
first. Reject an unsettled sale below $10. No reentry.

Reset for both windows. Use 251 ETF opens in calendar 2022 versus the
standalone Batch 35 ETF control. Use 921 UTC days from 2023-03-05 through
2025-09-10, carrying marks between the 632 ETF opens, against both venue
versions of capped core. Earlier macro sessions only initialize the
unchanged LowVol/SPY200 reference. Use signed variance (28), VolCap
55/20 and InvVol (20) with the $225 ETF ceiling and 25 bp per crypto
side times the cost multiplier. No crypto history is inferred for 2022.

On days when the lead ends below its running peak, measure signed Pearson
on the two drawdown depths and both Pearson and tied-midrank Spearman
on aligned simple net returns as in Batch 36. Require each strictly below
0.35 before display on every window, venue and tier. Undefined fails.
For descriptive retention also require positive 2× net in both windows
and zero candidate trips throughout. Report deflated Sharpe separately
at N=6 within each window and tier. Venue repeats are not new trials.
Cumulative trials, DSR and eligibility are unknown. No promotion.
