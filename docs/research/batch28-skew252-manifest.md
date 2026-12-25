# Batch 28 · Monthly ETF skewness

**Reject Skew252 as an improvement over monthly LowVol.** It returned
less in all 24 paired barbell cases and had a deeper maximum drawdown in
18. With no extra lag, fixed sizing and 2× fees, Coinbase net fell from
116.626383% to 79.447527%. Alpaca net fell from 120.983063% to 83.804208%.
Skew252 changed ETF positions 16 times versus nine for the control,
including final liquidation. In the [nine-manifest comparison](barbell500-unified-trainval-leaderboard.md),
Skew252 fixed ranked eighth and InvVol ninth on both venues.

**NOT_QUALIFIED · ROUTE_SHADOW_ONLY · tier3_locked: true**

## Combined account

Each cell gives net return % / maximum drawdown % on $500. Both rules
start flat on 2023-03-05 and finish flat on 2025-09-10 UTC. No account
tripped the $425 floor or 15% peak breaker, halted or left dust. The
six cases with lower Skew252 drawdown all used fixed sizing and one
extra session of lag. The scenarios share a history and are dependent.

| Venue | Allocator | Extra sessions | Cost | Skew252 | Monthly LowVol |
|---|---|---:|---:|---:|---:|
| Coinbase | Fixed | 0 | 1× | 82.102875 / 8.352616 | 118.996839 / 6.898417 |
| Coinbase | Fixed | 0 | 2× | 79.447527 / 8.883680 | 116.626383 / 6.923286 |
| Coinbase | Fixed | 0 | 3× | 76.800891 / 9.422400 | 114.264250 / 6.948262 |
| Coinbase | Fixed | 1 | 1× | 88.903785 / 7.196056 | 113.937818 / 8.414267 |
| Coinbase | Fixed | 1 | 2× | 86.229574 / 7.427961 | 111.559197 / 8.488378 |
| Coinbase | Fixed | 1 | 3× | 83.564181 / 7.664380 | 109.188998 / 8.563165 |
| Coinbase | InvVol | 0 | 1× | 58.650487 / 8.234259 | 113.872525 / 5.509136 |
| Coinbase | InvVol | 0 | 2× | 63.206577 / 8.508954 | 111.248986 / 5.664147 |
| Coinbase | InvVol | 0 | 3× | 60.710837 / 8.828637 | 105.728702 / 5.905110 |
| Coinbase | InvVol | 1 | 1× | 66.690749 / 7.570663 | 126.767276 / 5.604500 |
| Coinbase | InvVol | 1 | 2× | 64.665797 / 7.777066 | 124.482435 / 5.763755 |
| Coinbase | InvVol | 1 | 3× | 58.495292 / 6.626386 | 121.426146 / 5.999272 |
| Alpaca | Fixed | 0 | 1× | 86.296433 / 7.835039 | 123.190397 / 6.897894 |
| Alpaca | Fixed | 0 | 2× | 83.804208 / 7.969931 | 120.983063 / 6.922767 |
| Alpaca | Fixed | 0 | 3× | 81.320207 / 8.161513 | 118.783566 / 6.947748 |
| Alpaca | Fixed | 1 | 1× | 92.002665 / 7.068334 | 117.036697 / 8.413318 |
| Alpaca | Fixed | 1 | 2× | 89.495796 / 7.287984 | 114.825419 / 8.487428 |
| Alpaca | Fixed | 1 | 3× | 86.997247 / 7.511402 | 112.622063 / 8.562213 |
| Alpaca | InvVol | 0 | 1× | 62.371521 / 8.255906 | 112.923548 / 5.658188 |
| Alpaca | InvVol | 0 | 2× | 67.319003 / 8.574326 | 108.670965 / 5.874795 |
| Alpaca | InvVol | 0 | 3× | 64.759744 / 8.938732 | 104.625321 / 6.090991 |
| Alpaca | InvVol | 1 | 1× | 70.806897 / 7.688331 | 124.941031 / 5.635660 |
| Alpaca | InvVol | 1 | 2× | 68.694306 / 8.016925 | 122.336375 / 5.786375 |
| Alpaca | InvVol | 1 | 3× | 65.603558 / 8.400905 | 119.259439 / 6.021995 |

## ETF-only stress in 2022

With $225 in ETFs and $275 idle, Skew252 reduced account drawdown in
all six cases. Both rules lost money at the next open and gained with
one additional session. The return advantage reversed with that delay.
These figures cover the 251 ETF sessions from January 3 through December
30, with a flat start and final open liquidation. Neither breaker tripped.

| Extra sessions | Cost | Skew252 | Monthly LowVol |
|---:|---:|---:|---:|
| 0 | 1× | -0.649195 / 8.870057 | -0.119985 / 13.860470 |
| 0 | 2× | -0.784846 / 8.906546 | -0.256694 / 13.850245 |
| 0 | 3× | -0.920270 / 8.942977 | -0.393173 / 13.840022 |
| 1 | 1× | 2.529433 / 8.153426 | 0.848218 / 13.670107 |
| 1 | 2× | 2.387909 / 8.190818 | 0.710054 / 13.659880 |
| 1 | 3× | 2.246624 / 8.228150 | 0.572121 / 13.649654 |

## Matched design

At each completed month-end, rank GLD, QQQ, SMH, TLT and XLE using
adjusted closes. Require a positive 120-session return and positive
variance across 252 daily simple returns from 253 closes. Choose the
lowest signed squared skewness, `sign(m3) × m3² / m2³`, using exact
population central moments and lexical ties. Stay in cash if none
qualify. Execute at the next ETF open and carry the target until the next
decision. The first combined decision uses the March 2023 month-end.

The control samples the existing LowVol rule on those same dates. It
ranks positive 120-session gains by gain squared over positive 20-session
variance. The unified leaderboard retains its original daily LowVol
entries. Both combined rules use the same BTC/ETH VolCap 55/20 sleeve.
Lag 1 delays each leg by one of its own sessions, including the InvVol
sizing history. Breaker liquidation still takes priority at the next open.

Fixed uses $225 per sleeve and $50 idle. InvVol preserves the reserve and
the bounded $150–$300 split from 20 completed daily control returns.
The ETF entry floor is $100. At 1×, ETF entry/exit cost 5/5 bp and crypto
costs 15/25 bp fixed or 25/25 bp InvVol. All fees scale together.
Compare within allocator. InvVol sizing depends on the path of post-cost
marks, so higher fees can change later exposures.

## Evidence

The [exact pairs](batch28-skew252-manifest.json) include input and report
hashes, net and drawdown in percentage points, fees in USD, sides and
switches in ETF/crypto order, and breaker events. Percentages above are
rounded to six places, ties to even. The two fixed venue reports returned
identical 2022 results, counted once. The [reproduction notes](../specs/FLEET-751.md)
cover the pinned inputs and compiled manifest route. Train+Val only,
with no tuning, Holdout access, trading or qualification.
