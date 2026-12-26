# Batch 31 · How stable is the 120-session barbell?

**NOT_QUALIFIED · ROUTE_SHADOW_ONLY · tier3_locked: true**

**All 26 neighbors passed on both venues.** The lowest 2× net was
70.488694% and the highest was 109.469698%. Five neighbors exceeded
the center on both venues. The pass rate was stable, but the size of
the gain depended on the settings. With a 90-session lookback and
five-session cadence, extending the sizing window from 15 to 30 days
lifted 2× net by more than 21 points on each venue.

All 162 grid accounts had positive net in each annual slice. The
worst full-window drawdown was 11.192090%. Both pass definitions
gave 26/26. The separate BTC filter improved full-window net in all
24 matched comparisons. Neither screen produced a breaker trip or dust.

## Neighborhood around the Batch 29 center

The center uses a 120-session ETF lookback, a five-session rebalance
interval and 20 completed daily control returns for inverse-volatility
sizing. Each neighbor changes at least one setting. At each scheduled
open on the original 2021 ETF calendar, select the strongest strictly
positive gain among GLD, QQQ, SMH, TLT and XLE through the prior close.
Ties go to the alphabetically first fund. Begin flat. Crypto retains
the 55/20 breakout and the strict 4% VolCap entry test throughout this grid.

A pass requires positive net, no breaker trips or dust and drawdown
below 15% at 2× on both venues. The separate all-tier check also requires
zero trips, no dust and drawdown below 15% at every fee level. Both rates exclude
the center. Dispersion measures the median of the 26 absolute differences
from center net return, in percentage points, using unrounded values.

| Venue | Center net % | Neighbor range % | Median distance (pp) | Above center |
|---|---:|---:|---:|---:|
| Coinbase | 106.289964 | 70.488694 to 109.281200 | 5.178904 | 5/26 |
| Alpaca | 106.046157 | 70.500701 to 109.469698 | 4.596468 | 5/26 |

Each performance cell shows net return % / maximum drawdown %.
The final column applies the 2× test on both venues.

| Lookback | Cadence | Sizing window | Coinbase 2× | Alpaca 2× | Pass |
|---:|---:|---:|---:|---:|:---:|
| 90 | 3 | 15 | 89.776531 / 8.943165 | 90.040007 / 8.953644 | Yes |
| 90 | 3 | 20 | 92.085066 / 8.931755 | 92.285670 / 8.942198 | Yes |
| 90 | 3 | 30 | 88.062180 / 10.853149 | 88.278402 / 10.860609 | Yes |
| 90 | 5 | 15 | 70.488694 / 9.153278 | 70.500701 / 9.163616 | Yes |
| 90 | 5 | 20 | 72.392893 / 9.145736 | 72.345875 / 9.156038 | Yes |
| 90 | 5 | 30 | 92.104714 / 9.128340 | 92.336711 / 9.138589 | Yes |
| 90 | 10 | 15 | 84.340492 / 10.678709 | 84.614177 / 10.641811 | Yes |
| 90 | 10 | 20 | 103.124102 / 9.472023 | 103.468256 / 9.435497 | Yes |
| 90 | 10 | 30 | 101.584313 / 9.607867 | 102.208741 / 9.574466 | Yes |
| 120 | 3 | 15 | 97.300663 / 8.000424 | 97.473676 / 7.994981 | Yes |
| 120 | 3 | 20 | 102.229071 / 7.555008 | 102.289325 / 7.581099 | Yes |
| 120 | 3 | 30 | 100.236263 / 7.280171 | 100.108797 / 7.320933 | Yes |
| 120 | 5 | 15 | 106.508331 / 7.178558 | 106.239363 / 7.219344 | Yes |
| 120 | 5 | 20 | 106.289964 / 7.734395 | 106.046157 / 7.772537 | Yes |
| 120 | 5 | 30 | 105.241279 / 7.124950 | 105.132517 / 7.165147 | Yes |
| 120 | 10 | 15 | 105.848587 / 7.277634 | 105.881590 / 7.317596 | Yes |
| 120 | 10 | 20 | 106.067699 / 7.975577 | 105.791417 / 7.998282 | Yes |
| 120 | 10 | 30 | 107.841476 / 7.209276 | 107.360318 / 7.248599 | Yes |
| 150 | 3 | 15 | 95.440086 / 8.023255 | 95.710035 / 8.023255 | Yes |
| 150 | 3 | 20 | 101.894120 / 8.023255 | 102.101296 / 8.023255 | Yes |
| 150 | 3 | 30 | 101.829889 / 8.023255 | 102.153747 / 8.023255 | Yes |
| 150 | 5 | 15 | 96.998551 / 8.425198 | 97.193242 / 8.425198 | Yes |
| 150 | 5 | 20 | 100.637807 / 8.425198 | 100.798083 / 8.425198 | Yes |
| 150 | 5 | 30 | 99.224983 / 8.425198 | 99.536089 / 8.425198 | Yes |
| 150 | 10 | 15 | 107.201840 / 6.927938 | 107.430703 / 6.938447 | Yes |
| 150 | 10 | 20 | 109.281200 / 6.927938 | 109.469698 / 6.938447 | Yes |
| 150 | 10 | 30 | 106.758602 / 6.927938 | 106.922056 / 6.938447 | Yes |

## BTC signed variance

The screen replaces VolCap with a gate on both entries and holds.
For the open at day *t*, use BTC’s 28 daily close-to-close returns
ending at *t−1*. Let *U* and *D* sum squared positive and squared
negative returns respectively. If *U + D* is positive and
*(U − D) / (U + D)* is nonnegative, allow the BTC/ETH 55/20 breakout.
Otherwise hold crypto cash, exiting any position at this open. The
equal-budget control uses the same gate. The monthly label means a
rolling 28-day window evaluated daily.

An independent exact count permitted 562 of 864 eligible decision
opens on Coinbase and 568 on Alpaca. These counts exclude the first
56 warm-up bars and terminal liquidation. They count opportunities,
including days with no breakout.

Compared with the [matched Batch 30 VolCap accounts](batch30-sizing-isolation-and-veto.md),
signed variance raised full-window net in 24/24 comparisons. Maximum
drawdown fell in 15, tied in six and rose in three. All three increases
were on Coinbase with fixed sizing and 120-session rotation. The timing
matters. No partial-2023 net improved, 16/24 improved in 2024 and
24/24 improved in partial 2025. The same observations underlie all
fee levels. These comparisons do not establish independent replication.

The table shows 2× results. The last column subtracts matched VolCap net
from signed-variance net in percentage points.

| ETF | Sizing | Venue | Full | 2023 partial | 2024 | 2025 partial | Full Δ |
|---|---|---|---:|---:|---:|---:|---:|
| 120d | InvVol | Coinbase | 108.389911 / 7.734395 | 32.761503 / 7.734395 | 35.366121 / 5.776218 | 15.956352 / 4.563839 | 2.099947 |
| 120d | InvVol | Alpaca | 110.414024 / 7.772537 | 32.813458 / 7.772537 | 37.106543 / 5.836623 | 15.551189 / 4.664645 | 4.367867 |
| 120d | Fixed | Coinbase | 104.533471 / 10.663577 | 35.829688 / 8.122870 | 30.450442 / 10.663577 | 15.431445 / 5.872303 | 3.833847 |
| 120d | Fixed | Alpaca | 112.312929 / 10.474363 | 35.849991 / 8.130233 | 32.827352 / 10.474363 | 17.660127 / 5.629483 | 7.175754 |
| LowVol | InvVol | Coinbase | 98.264413 / 5.329511 | 25.362658 / 5.329511 | 38.722491 / 5.295580 | 14.006522 / 5.021810 | 6.157074 |
| LowVol | InvVol | Alpaca | 99.357549 / 5.341169 | 25.402887 / 5.341169 | 39.959387 / 4.687238 | 13.585558 / 5.150061 | 7.731370 |
| LowVol | Fixed | Coinbase | 95.643894 / 7.489307 | 26.248855 / 6.460280 | 35.593268 / 7.489307 | 14.288024 / 6.084380 | 3.833847 |
| LowVol | Fixed | Alpaca | 103.423352 / 7.489386 | 26.269159 / 6.460280 | 38.149702 / 7.489386 | 16.614772 / 5.828477 | 7.175754 |

## Accounting and evidence

The common account runs March 5, 2023 through September 10, 2025 UTC.
Only 2024 is a full year. Each account starts with $225 per sleeve
and a $50 reserve. Fixed holds those budgets. InvVol bounds each sleeve
at $150–$300, resizing only on eligible highs using completed equal-book
returns, including cash days. Signed-variance InvVol uses 20 returns.
The daily LowVol ETF rule ranks positive 120-session gains adjusted for
20-return volatility. Both sleeves use next-open execution. Buy and
sell fees are 5 bp for ETFs and 25 bp for crypto before 1×, 2× or 3× stress.

The $425 floor and 15% drawdown latch remain in force across year
boundaries. A simultaneous breach counts once. Open positions liquidate
at the next available opens. Each year starts with the prior mark and
resets only its local drawdown high. The 302, 366 and 253 daily marks
compound to the full result.

The [exact JSON](batch31-120d-plateau-and-btc-var.json) records all 186
account tiers and 558 annual slices. Each window holds net return and
maximum drawdown as exact fractions of one, then distinct breaker dates
as a count. Tables round once to six places, ties to even.
[Reproduction and checks](../specs/FLEET-766.md) include the compiled
commands and input pins. The sealed period was untouched. No parameter
was selected for promotion.
