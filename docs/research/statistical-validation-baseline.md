# How much evidence is there against holding?

**Neither family rejects the null at 5%.** BTC SMA gained 94.26%,
but its standalone SPA p-value against holding was 0.3643. ETH BRK150
gained 49.81%, yet even its own net return interval included zero.
All 12 active Sharpe intervals straddle zero.

|Asset|CSCV PBO|Family SPA p|Family Reality Check p|SMA alone SPA p|
|---|---:|---:|---:|---:|
|BTC|31/70|1129/2001|1158/2001|729/2001|
|ETH|32/70|1179/2001|1173/2001|783/2001|

## What went into the test

The [pinned benchmark](real-btc-eth-benchmark.md) supplies 1,815 consecutive
daily returns per rule, from 2022-01-01 through 2026-12-20 UTC. For each
asset, take the combined daily curves at 25 bp taker plus 5 bp adverse
slippage. Use each exact closing equity divided by the preceding mark
minus one, starting with cash. The curves already include modeled fees,
annual book resets and final sales. The SMA uses 20/100 closes. There is
no 7/21 run in this family. The v4 aggregate rows cannot supply equivalent
daily paths. Lake prices alone would omit strategy exposure and costs.

Each family includes BRK150, momentum7, ROC9, SMA, Donchian and voltrend.
Holding the same coin is the control. The two families are tested separately.
The single SMA comparison is descriptive after seeing the leaderboard.
No adjustment covers the broader search across assets, parameter variants
or earlier experiments. This history was reused and has no prospective
holdout. Daily marks alone cannot establish trade counts.

For the SPA and Reality Check sample gate, count executed trades as
defined by [the benchmark](../../pkg/backtest/benchmark519/benchmark.py)
in `trade()`. Each buy or sale contributes at most one pretrade NAV
to cumulative turnover. Its integer part therefore certifies at least
17 executions per BTC candidate and 25 per ETH candidate, including
at least 25 for each SMA. Hold is the fixed control, outside the search.
These bounds cannot establish 15 completed round trips or independent
bets. In particular, the SMA's 25.9935 turns represent only 13 full
entry/exit cycles. Do not interpret daily p-values as trade-level evidence.

### BTC/USD

Each cell gives the estimate [95% interval], rounded to four decimals.

|Rule|Net return|Sharpe|Sortino|
|---|---:|---:|---:|
|hold|-0.0249 [-0.9151, 8.2570]|0.2470 [-0.6526, 1.1434]|0.3555 [-0.8744, 1.7539]|
|brk150|0.2367 [-0.2278, 1.0934]|0.4178 [-0.5041, 1.1478]|0.7419 [-0.6780, 2.7462]|
|momentum7|0.0644 [-0.0961, 0.3117]|0.2310 [-0.4962, 0.6915]|0.3703 [-0.6119, 1.3928]|
|roc9|-0.2593 [-0.8358, 2.3392]|-0.0193 [-0.9739, 0.8840]|-0.0290 [-1.3433, 1.4600]|
|sma|0.9426 [-0.5178, 7.1470]|0.5714 [-0.3100, 1.4133]|0.8872 [-0.4452, 2.4012]|
|donchian|0.5348 [-0.6515, 5.6688]|0.4350 [-0.5660, 1.3714]|0.6561 [-0.7686, 2.3038]|
|voltrend|0.6181 [-0.5295, 4.7852]|0.4812 [-0.4268, 1.3646]|0.7414 [-0.5966, 2.2964]|

|Rule|Calmar|Ulcer|Max drawdown|
|---|---:|---:|---:|
|hold|-0.0076 [-0.4160, 1.1383]|0.3493 [0.1843, 0.7528]|0.6699 [0.4466, 0.9509]|
|brk150|0.2156 [-0.1815, 1.5915]|0.1046 [0.0304, 0.1983]|0.2025 [0.0797, 0.3327]|
|momentum7|0.1923 [-0.1895, 0.8860]|0.0388 [0.0093, 0.0862]|0.0657 [0.0311, 0.1410]|
|roc9|-0.1066 [-0.3530, 0.6972]|0.3262 [0.1553, 0.6457]|0.5495 [0.3507, 0.8726]|
|sma|0.3493 [-0.2048, 1.7666]|0.1730 [0.0955, 0.4654]|0.4090 [0.2571, 0.7075]|
|donchian|0.2118 [-0.2674, 1.5382]|0.2051 [0.1034, 0.5303]|0.4248 [0.2648, 0.7676]|
|voltrend|0.2515 [-0.2220, 1.5467]|0.1659 [0.0893, 0.4669]|0.4041 [0.2395, 0.6931]|

### ETH/USD

Each cell gives the estimate [95% interval], rounded to four decimals.

|Rule|Net return|Sharpe|Sortino|
|---|---:|---:|---:|
|hold|-0.5928 [-0.9826, 7.6686]|0.0789 [-0.8222, 0.9695]|0.1146 [-1.1268, 1.5157]|
|brk150|0.4981 [-0.0320, 1.6122]|0.8270 [-0.0405, 1.5793]|1.8296 [-0.0671, 4.5914]|
|momentum7|-0.1202 [-0.3078, 0.0910]|-0.2552 [-0.8222, 0.2585]|-0.3921 [-1.0508, 0.4760]|
|roc9|-0.5663 [-0.9456, 2.9605]|-0.1363 [-1.1198, 0.8108]|-0.2072 [-1.5491, 1.3469]|
|sma|0.2834 [-0.7503, 6.8256]|0.3267 [-0.4958, 1.2110]|0.4861 [-0.6883, 1.9656]|
|donchian|-0.6064 [-0.9351, 1.0472]|-0.3074 [-1.2234, 0.5604]|-0.4352 [-1.5997, 0.8785]|
|voltrend|0.2955 [-0.6255, 4.3638]|0.3224 [-0.5407, 1.2510]|0.4893 [-0.7473, 2.0846]|

|Rule|Calmar|Ulcer|Max drawdown|
|---|---:|---:|---:|
|hold|-0.2233 [-0.5619, 0.8577]|0.4624 [0.2672, 0.8537]|0.7401 [0.5926, 0.9909]|
|brk150|0.8721 [-0.0475, 2.8497]|0.0452 [0.0179, 0.1150]|0.0971 [0.0557, 0.2157]|
|momentum7|-0.1417 [-0.2234, 0.1690]|0.0908 [0.0326, 0.2155]|0.1795 [0.0773, 0.3371]|
|roc9|-0.2497 [-0.4632, 0.5786]|0.4255 [0.2247, 0.7832]|0.6195 [0.4960, 0.9650]|
|sma|0.0988 [-0.3021, 1.3406]|0.3188 [0.1365, 0.6114]|0.5207 [0.3468, 0.8474]|
|donchian|-0.2357 [-0.4482, 0.3115]|0.4855 [0.2054, 0.7588]|0.7256 [0.4286, 0.9470]|
|voltrend|0.1366 [-0.2611, 1.3033]|0.2463 [0.1047, 0.5053]|0.3911 [0.2614, 0.7494]|

## Reading the estimates

* All returns and drawdowns use fractions. Sharpe uses sample deviation
  and Sortino uses the root mean squared negative part over all days.
  Both use zero hurdle and √365. Calmar divides compound annual growth
  by maximum drawdown magnitude. Ulcer is RMS drawdown across closing
  marks. The initial mark participates in the peak.
* Politis–Romano stationary draws start uniformly and restart uniformly
  with probability 0.1 at each next day, wrapping at the end. Each call
  starts its own Random(552) and takes 2,000 draws. The marginal 95%
  intervals interpolate empirical quantiles at (B−1)q. A missing bound
  means at least one undefined draw. Resampling assumes stationarity
  and does not rerun decisions on new prices.
* [CSCV](https://www.davidhbailey.com/dhbpapers/backtest-prob.pdf) uses
  all 70 oriented halves of eight contiguous partitions of 226 or 227 days.
  Rank by arithmetic daily mean, weighting days equally. Count an in-sample
  winner at or below the out-of-sample median by midrank, splitting credit
  equally across tied winners. This measures selection instability, not
  the chance that a strategy loses money.
* White's Reality Check takes the maximum mean daily excess return over
  hold, floored at zero. Hansen's [SPA](https://doi.org/10.1198/073500105000000063)
  divides each mean by the bootstrap standard deviation of its resampled
  means. Both use the same dates across columns. Center every bootstrap
  mean under the null, retaining the negative mean for SPA only when its
  observed standardized value is below −√(2 log log T). Compare floored
  maxima with ≥ and report (exceedances + 1) / 2,001. A small p-value
  would challenge the joint null of no positive expected differential.
  Compounded wealth and average daily excess return can rank rules differently.

## Reproduction

From the repository root, set D to the private #519 export directory.
Verify both files before loading. Only summary statistics should leave it.

```sh
(
  set -e
  export PYTHONPATH="$PWD"
  cd "$D"
  sha256sum -c - <<'PINS'
0077d176b169f706aa4d59bb0599e624f73569571921c554c45ee2c80a65fa68  leaderboard.json
d5c9b2d22d93f73dbbbb6e54e183383bba4834743c6b2b1ad492e44b205f8f53  curves-exact.json
PINS
  python3 -B -m research.stats.baseline
)
```

Use `bootstrap.bootstrap(x)`, `tail.tail(x)`, `pbo.pbo(rows, S=8)`
and `spa.spa(rows, benchmark="cash", n_trades=counts)` in the corresponding
`research.stats` modules. Pass a same-date hold vector instead of
`"cash"` for buy and hold. Numeric arrays require aligned, finite,
daily simple returns in chronological order. Each row is one day.
Pass one integer execution count per candidate or a certified lower
bound for the least active candidate. Missing evidence or a count below
15 suppresses both p-values for the entire family.
The private reader verifies calendar continuity and family membership.

Daily calls require 160 days, CSCV also requires two columns and 20 days
per partition. Constant series and constant excess returns invalidate
inference. These guards return `INSUFFICIENT_SAMPLES` or `ZERO_VARIANCE`.
Tail CVaR averages the worst 5% or 1% with fractional boundary mass and
negates the return. Duration counts consecutive underwater closes,
including the unfinished spell. Moments use population denominators.
`tail.trades(pnl)` takes at least 15 ordered closed net P&Ls, bootstraps
mean expectancy independently by default, and divides gains by absolute
losses for profit factor. Undefined ratios are null.
