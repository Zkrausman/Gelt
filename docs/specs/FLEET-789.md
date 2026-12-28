---
ticket: FLEET-789
issue: https://github.com/Zkrausman/Gelt/issues/585
title: Batch 36 crypto washout rebound
base: 828fe57daef97bbb9a66a90758d90928b0c3f8e9
scope: Tier 1 offline Train+Val
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_accessed: false
batch_width: 4
---

## Preregistration

Freeze the 120d, LowVol, VolCap and SignedVar family after Batch 35.
No new neighbors. Use its capped core only as a fixed reference.
Reserve exactly BTC/USD × {3, 5} and ETH/USD × {3, 5}. Each is an
independent long-only account. There is no ranking across the four.

Before open i, update one independent, ungated 55/20 BTC/ETH Donchian
signal using only completed closes, including persistent holds. Require
its full 56-close history and an empty signal. Enter the named coin
only when its last close is strictly below all preceding 20 closes and
at least 8% below the close three intervals earlier. The fixed threshold
identifies a sharp multiday selloff reaching a fresh low. Batch 12 instead
ranked declines from intraday highs above SMA200 and used a mean exit.
Exit at open i+3 or i+5, earlier on trend resumption, after a breaker or
at the last open. No same-open reentry or pyramiding.

Start $500 with $275 idle. Buy up to $225 including fees, limited by
sleeve cash, minimum $150 gross. Sell at least $10 gross or refuse
unsettled evidence. Use 25 bp per crypto side and 5 bp per ETF side,
multiplied by 1, 2 and 3. Latch on post-cost equity ≤ $425 or drawdown
≥ 15%, exit next open and never restart. Score only 921 UTC daily opens
from 2023-03-05 through 2025-09-10 inclusive, including cash days and
the initial zero return. Prior ETF closes initialize signals only.

Compare each series to the same venue and cost tier of the frozen
`macro6_lowvol_spy200_cap225`, `signedvar_volcap_55_20`, `invvol`
path with enforced breakers. Measure signed Pearson and tied-midrank
Spearman on exact simple net returns, both full window and on dates
when the lead ends strictly below its running peak. Include declines
and underwater rebounds, exclude recoveries. Require all four strictly
below 0.35 on both venues at all tiers. Undefined correlations fail.
Require positive net on both venues at 2× and zero trips throughout.
An active result is descriptive only. Otherwise record rejection.

Four is the batch width only. Report a separate batch-local DSR
approximation per venue and cost using #587's submitted Sharpe dispersion
and sampling-error floor. No historical dispersion or cumulative count
is attested, so leave cumulative DSR and eligibility unevaluated.
Do not reset or modify a trial ledger. No selection or qualification.
