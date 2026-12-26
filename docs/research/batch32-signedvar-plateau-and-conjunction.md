# Batch 32 · Sensitivity of the BTC signed-variance barbell

**NOT_QUALIFIED · ROUTE_SHADOW_ONLY · tier3_locked: true**

**All 26 neighbors passed both risk screens.** Return was more sensitive.
At twice the base fees, the lowest net was 59.800651% and the highest
was 113.659912%. Only one neighbor exceeded the center on both venues.
The best and worst settings occurred on the same two tuples on each
venue. Neither changes the prespecified center.

## The 27-point grid

The center is [Batch 31](batch31-120d-plateau-and-btc-var.md)'s
`barbell500-120d-signedvar-invvol`. Each tuple specifies completed BTC
returns, ETF lookback sessions and completed daily equal-budget returns
for inverse-volatility sizing. The ETF clock stays at five sessions,
anchored in 2021. At each scheduled open, choose the strongest positive
prior-close gain among GLD, QQQ, SMH, TLT and XLE. Start flat and break
ties alphabetically.

For each BTC window, sum squared gains and squared losses separately.
Trading requires positive total variance and gains at least as large
as losses. This gate governs both BTC and ETH at the next open. A closed
gate exits an existing position. Otherwise buy the strongest breakout
above the previous 55 closes and exit below the previous 20 closes.
The grid omits VolCap. InvVol uses the same signals in its equal-budget
control, includes cash days and limits each sleeve to $150–$300.

A neighbor passes if **both venues** have positive net, drawdown below
15%, zero breaker trips and zero dust at 2×. The second screen also
checks risk at 1× and 3×. Both passed 26/26, excluding the center.
The worst full-window drawdown across the 162 runs was 9.654502%.
All 486 annual returns were positive. The smallest was 0.915482%.

| Venue | Center net % | Neighbor range % | Median absolute distance (pp) | Above center |
|---|---:|---:|---:|---:|
| Coinbase | 108.389911 | 59.823351–110.785926 | 8.160590 | 2/26 |
| Alpaca | 110.414024 | 59.800651–113.659912 | 10.181316 | 1/26 |

Distance uses each neighbor’s absolute difference from center net at
2×, then the mean of the two middle distances. Cells below show 2× net
return % / maximum drawdown %. The center is bold.

| BTC | ETF | InvVol | Coinbase | Alpaca |
|---:|---:|---:|---:|---:|
| 21 | 90 | 15 | 87.891366 / 8.277952 | 89.477383 / 8.338838 |
| 21 | 90 | 20 | 90.894575 / 8.273640 | 91.094960 / 8.334303 |
| 21 | 90 | 30 | 91.767892 / 8.261171 | 92.019705 / 8.321495 |
| 21 | 120 | 15 | 100.987856 / 6.352526 | 100.718580 / 6.441684 |
| 21 | 120 | 20 | 100.372514 / 6.904322 | 100.218199 / 6.990386 |
| 21 | 120 | 30 | 108.086982 / 6.311144 | 108.009404 / 6.398994 |
| 21 | 150 | 15 | 96.382358 / 8.425198 | 96.791838 / 8.425198 |
| 21 | 150 | 20 | 100.872388 / 8.425198 | 100.918650 / 8.425198 |
| 21 | 150 | 30 | 106.044196 / 8.425198 | 106.183739 / 8.425198 |
| 28 | 90 | 15 | 91.615445 / 9.153278 | 93.268219 / 9.163616 |
| 28 | 90 | 20 | 95.873291 / 9.145736 | 97.216330 / 9.156038 |
| 28 | 90 | 30 | 95.173322 / 9.128340 | 96.863012 / 9.138589 |
| 28 | 120 | 15 | 108.650809 / 7.178558 | 110.289854 / 7.219344 |
| **28** | **120** | **20** | **108.389911 / 7.734395** | **110.414024 / 7.772537** |
| 28 | 120 | 30 | 110.785926 / 7.124950 | 113.659912 / 7.165147 |
| 28 | 150 | 15 | 100.086127 / 8.425198 | 101.293136 / 8.425198 |
| 28 | 150 | 20 | 103.718629 / 8.425198 | 104.673383 / 8.425198 |
| 28 | 150 | 30 | 106.857278 / 8.425198 | 107.970274 / 8.425198 |
| 35 | 90 | 15 | 59.823351 / 9.153278 | 59.800651 / 9.163616 |
| 35 | 90 | 20 | 60.359931 / 9.145736 | 60.314899 / 9.156038 |
| 35 | 90 | 30 | 61.631181 / 9.128340 | 61.626538 / 9.138589 |
| 35 | 120 | 15 | 101.094029 / 7.178558 | 100.924426 / 7.219344 |
| 35 | 120 | 20 | 101.306389 / 7.734395 | 100.247219 / 7.772537 |
| 35 | 120 | 30 | 102.958598 / 7.124950 | 102.895857 / 7.165147 |
| 35 | 150 | 15 | 96.223901 / 8.425198 | 96.201076 / 8.425198 |
| 35 | 150 | 20 | 98.476582 / 8.425198 | 98.456159 / 8.425198 |
| 35 | 150 | 30 | 100.758712 / 8.425198 | 100.711006 / 8.425198 |

## Does adding VolCap resolve the drawdown increases?

**No.** Requiring both filters preserved all 24 full-window net gains
over VolCap alone. Maximum drawdown still rose in the same three cases,
all on the Coinbase fixed 120-session account. At 2× the conjunction
reduced drawdown from 10.663577% for signed variance to 10.550240%,
still above VolCap’s 10.507616%.

The conjunction applies the 28-return BTC condition to entries and
holds. A new winner must also have population standard deviation below
4% over 20 completed returns. Rejecting it leaves the sleeve in cash.
The rule never substitutes a runner-up or sells solely on a volatility
spike. LowVol ranks positive 120-session ETF gains daily, adjusted
for 20-return volatility. The matched fixed control uses the same
25 bp base crypto fees as InvVol.

Each comparison holds ETF rule, sizing, venue and fee tier constant.
Counts give higher / equal / lower net in 24 pairs per window.
The last column gives lower / equal / higher full-window maximum drawdown.

| Comparison | Full | Partial 2023 | 2024 | Partial 2025 | Full DD |
|---|---:|---:|---:|---:|---:|
| Signed vs VolCap | 24 / 0 / 0 | 0 / 24 / 0 | 16 / 0 / 8 | 24 / 0 / 0 | 15 / 6 / 3 |
| Both vs VolCap | 24 / 0 / 0 | 0 / 24 / 0 | 24 / 0 / 0 | 24 / 0 / 0 | 15 / 6 / 3 |
| Both vs signed | 23 / 0 / 1 | 0 / 24 / 0 | 23 / 0 / 1 | 18 / 0 / 6 | 6 / 17 / 1 |

At 2× the full-window cells show net % / maximum drawdown %.

| ETF | Sizing | Venue | VolCap | Signed | Both |
|---|---|---|---:|---:|---:|
| 120d | InvVol | Coinbase | 106.289964 / 7.734395 | 108.389911 / 7.734395 | 111.501034 / 7.734395 |
| 120d | InvVol | Alpaca | 106.046157 / 7.772537 | 110.414024 / 7.772537 | 112.146696 / 7.772537 |
| 120d | Fixed | Coinbase | 100.699624 / 10.507616 | 104.533471 / 10.663577 | 107.374583 / 10.550240 |
| 120d | Fixed | Alpaca | 105.137175 / 10.509846 | 112.312929 / 10.474363 | 115.178249 / 10.363365 |
| LowVol | InvVol | Coinbase | 92.107339 / 6.223567 | 98.264413 / 5.329511 | 98.403273 / 5.329511 |
| LowVol | InvVol | Alpaca | 91.626179 / 6.369029 | 99.357549 / 5.341169 | 99.565734 / 5.341169 |
| LowVol | Fixed | Coinbase | 91.810047 / 7.690409 | 95.643894 / 7.489307 | 98.485007 / 7.489307 |
| LowVol | Fixed | Alpaca | 96.247599 / 7.732495 | 103.423352 / 7.489386 | 106.288672 / 7.489386 |

The exception on full net against signed variance was Coinbase 120-session
InvVol at 1×, down from 112.223554% to 110.784651%. The sole drawdown
increase against signed variance was Alpaca LowVol InvVol at 3×,
from 5.478787% to 5.478980%.

A separate check of completed-close signals identified two ETH round
trips removed by VolCap on both venues. The May 22 to June 11, 2024
trade lost 4.222985% on Coinbase and 4.286484% on Alpaca at 2×.
The August 23 to 24, 2025 trade lost 2.090598% and 2.080894%.
These are per-entry returns using the exit open divided by the entry
open, multiplied by 995/1005 for both fees, less one. The JSON records
each entry’s population variance, above the 0.0016 threshold. Fixed
crypto sides fell from 24 to 20 on Coinbase and 22 to 18 on Alpaca.
InvVol also changes future sizing when the control history changes.

## Partial 2023 was a tie

[Batch 31](batch31-120d-plateau-and-btc-var.md) recorded zero net
improvements in partial 2023. Exact comparison with [Batch 30](batch30-sizing-isolation-and-veto.md)
shows **24 ties and zero losses**. All three variants also had identical
drawdowns for every matched pair in this slice. There was no shortfall
for the conjunction to recover.

Of 302 daily opens from March 5 through December 31, the first 56 were
breakout warmup. Of the remaining 246, the 28-return BTC gate permitted
151 on Coinbase and 157 on Alpaca. Neither venue had a quiet breakout
blocked while flat. Both entries passed VolCap, and the BTC gate never
forced an earlier sale. The 95 and 89 closed-gate days therefore made
no difference to the trades. ETH never entered.

The 120-session fixed control at 2× isolates the crypto sleeve from
allocation transfers. Each filter produced the following same sequence
within each venue. Values are post-fee sleeve equity in USD, starting
from $225. The December mark includes an open BTC position.

| UTC open | Action | Coinbase | Alpaca |
|---|---|---:|---:|
| June 22 | Buy BTC | 223.8806 | 223.8806 |
| July 19 | Sell on the 20-close low | 221.7370 | 221.8076 |
| October 17 | Buy BTC again | 220.6338 | 220.7040 |
| December 31 | Mark BTC without selling | 325.9916 | 326.0932 |

The first round trip lost $3.2630 on Coinbase and $3.1924 on Alpaca.
The later position more than offset it. Total crypto fees through
December were $3.3368 and $3.3375 respectively. The [exact record](batch32-signedvar-plateau-and-conjunction.json)
includes the six traces, each with its account return, open counts,
blocked breakouts, events and fees.

## Accounting and limits

All runs use the same March 5, 2023 through September 10, 2025 UTC
observations. The three annual slices contain 302, 366 and 253 daily
marks. Only 2024 covers a full year. Each account starts with two
$225 sleeves and $50 cash in reserve. Per-side costs are 5 bp for ETFs
and 25 bp for crypto at 1×, multiplied by one, two or three. The $425
hard floor and 15% peak drawdown breaker persist across years. A joint
breach counts once. Only the local drawdown high resets in January.
There were zero trips and zero dust across the grid and manifest runs.

The JSON contains 162 grid and 72 manifest tier records including
repeated controls, with 702 annual slices. Each window stores exact
net return and maximum drawdown as fractions of one, then distinct
breaker trips. Returns and differences round once to six decimal places,
ties to even. See [FLEET-769](../specs/FLEET-769.md) for the compiled
commands, input provenance and checks. The runs reuse historical data
and provide no independent forward evidence. The sealed period was
untouched. No account was promoted.
