# How stable were the daily BTC and ETH results?

Across both costs and five start dates, the frozen tests gave these verdicts.

|Asset|Rule|Verdict|Neighbors beating hold, 5 / 10 bp|Center wins out of 5, 5 / 10 bp|
|---|---|---|---:|---:|
|BTC/USD|SMA20/100|ROBUST_PLATEAU|100.00% / 100.00%|5 / 5|
|BTC/USD|EMA6/95|MIXED|62.50% / 62.50%|5 / 5|
|BTC/USD|SMA7/21|FRAGILE_SPIKE|12.50% / 0.00%|3 / 3|
|BTC/USD|BRK150|MIXED|100.00% / 100.00%|3 / 3|
|ETH/USD|SMA20/100|ROBUST_PLATEAU|100.00% / 100.00%|5 / 5|
|ETH/USD|EMA6/95|ROBUST_PLATEAU|100.00% / 100.00%|5 / 5|
|ETH/USD|SMA7/21|ROBUST_PLATEAU|100.00% / 100.00%|4 / 4|
|ETH/USD|BRK150|ROBUST_PLATEAU|100.00% / 100.00%|5 / 5|

The [frozen protocol](../specs/FLEET-527.md) excludes the center from each grid. ROBUST_PLATEAU requires a center win, ≥75% neighbor wins and ≥4/5 date wins at both costs. FRAGILE_SPIKE means ≤25% neighbors or ≤1/5 dates won at either cost. It can also indicate broad weakness. Other results are MIXED.

## Neighbors on the original calendar

Returns and peak drawdown magnitudes are percentages. Wins use exact wealth before rounding. Beating a losing hold can still mean losing money.

|Asset|Rule|Slip bp|Center %|Hold %|Wins / neighbors|Net % min / median / max|Worst DD %|
|---|---|---:|---:|---:|---:|---:|---:|
|BTC/USD|SMA20/100|5|94.26|-2.49|8 / 8|17.29 / 31.74 / 94.41|49.65|
|BTC/USD|SMA20/100|10|91.75|-2.98|8 / 8|15.42 / 30.30 / 91.52|49.80|
|BTC/USD|EMA6/95|5|49.65|-2.49|5 / 8|-8.05 / 29.47 / 48.25|45.09|
|BTC/USD|EMA6/95|10|47.13|-2.98|5 / 8|-9.87 / 27.54 / 45.90|45.53|
|BTC/USD|SMA7/21|5|12.40|-2.49|1 / 8|-32.13 / -13.56 / 0.69|64.90|
|BTC/USD|SMA7/21|10|7.13|-2.98|0 / 8|-35.25 / -17.98 / -4.51|65.56|
|BTC/USD|BRK150|5|23.67|-2.49|4 / 4|18.69 / 22.51 / 23.03|20.25|
|BTC/USD|BRK150|10|17.28|-2.98|4 / 4|13.13 / 16.31 / 16.68|21.00|
|ETH/USD|SMA20/100|5|28.34|-59.28|8 / 8|-52.24 / 6.87 / 59.00|64.41|
|ETH/USD|SMA20/100|10|26.68|-59.48|8 / 8|-52.99 / 5.38 / 56.79|64.55|
|ETH/USD|EMA6/95|5|-18.46|-59.28|8 / 8|-41.23 / -31.87 / -16.68|63.16|
|ETH/USD|EMA6/95|10|-19.92|-59.48|8 / 8|-42.16 / -33.33 / -18.00|63.64|
|ETH/USD|SMA7/21|5|-32.53|-59.28|8 / 8|-48.41 / -30.03 / 7.23|67.19|
|ETH/USD|SMA7/21|10|-35.76|-59.48|8 / 8|-50.93 / -33.52 / 2.82|68.67|
|ETH/USD|BRK150|5|49.81|-59.28|4 / 4|30.23 / 34.22 / 47.70|11.42|
|ETH/USD|BRK150|10|44.22|-59.48|4 / 4|26.01 / 28.96 / 42.62|12.39|

## Moving the fold boundaries

Each column gives center minus matched hold in percentage points. Shift all five folds together by the indicated days, retaining their lengths. The overlapping samples measure date sensitivity only. They provide no independent or prospective test.

|Asset|Rule|Slip bp|Net % min / median / max|0|−7|−30|−90|−180|
|---|---|---:|---:|---:|---:|---:|---:|---:|
|BTC/USD|SMA20/100|5|66.71 / 94.26 / 153.90|96.75|103.35|72.75|77.71|71.20|
|BTC/USD|SMA20/100|10|64.39 / 91.75 / 150.37|94.73|101.30|70.90|75.06|68.91|
|BTC/USD|EMA6/95|5|49.65 / 81.33 / 120.84|52.14|70.00|126.89|27.82|9.08|
|BTC/USD|EMA6/95|10|47.13 / 78.09 / 116.90|50.10|67.74|123.42|24.86|6.70|
|BTC/USD|SMA7/21|5|1.70 / 12.40 / 23.31|14.89|11.50|7.75|-63.02|-48.94|
|BTC/USD|SMA7/21|10|-3.16 / 7.13 / 17.30|10.11|7.16|3.35|-67.77|-54.09|
|BTC/USD|BRK150|5|17.53 / 23.67 / 23.67|26.16|32.86|29.71|-58.65|-54.72|
|BTC/USD|BRK150|10|11.13 / 17.28 / 17.28|20.26|26.93|23.80|-64.18|-60.27|
|ETH/USD|SMA20/100|5|0.76 / 14.52 / 57.29|87.62|79.09|69.04|77.80|44.92|
|ETH/USD|SMA20/100|10|-0.64 / 13.04 / 55.25|86.16|77.67|67.80|76.16|43.79|
|ETH/USD|EMA6/95|5|-24.24 / 0.70 / 35.04|40.81|40.52|68.99|41.49|65.44|
|ETH/USD|EMA6/95|10|-25.81 / -1.68 / 31.57|39.56|39.12|66.76|38.90|62.33|
|ETH/USD|SMA7/21|5|-40.61 / -32.53 / -17.27|26.75|30.17|27.67|-0.13|13.13|
|ETH/USD|SMA7/21|10|-43.62 / -35.76 / -21.38|23.72|27.22|24.82|-3.83|9.37|
|ETH/USD|BRK150|5|24.60 / 49.81 / 49.81|109.08|114.56|118.09|51.14|55.00|
|ETH/USD|BRK150|10|19.59 / 44.22 / 44.22|103.70|109.15|112.66|45.91|50.34|

## Scope and reproduction

Alpaca 2,180 UTC daily bars per asset, 2021-01-01 through 2026-12-20. Original folds start each January from 2022 through 2026 and end at year-end or the last bar. Each starts flat with $10,000 and exits at its final close. Compound across resets. Hold buys once per fold. Decisions at open D use closes through D−2. Both sides pay 25 bp taker plus 5 bp (1×) or 10 bp (2×) slippage.

The [benchmark](real-btc-eth-benchmark.md) supplies SMA20/100 and BRK150. The [cited transfers](paper-sweep-gap-report.md) cover BTC EMA6/95 and SMA7/21 only. ETH crossovers are hypothetical. No paper replication, selection or promotion.

Page SHA-256 `190c1b127bf8ab61eb9437ae9cb4515d4d41ac1906b619df8eb0121c92540e86`.

Reproduced #340 leaderboard SHA-256 `23555bed8e976d7011e2ad3238cf0cf2bfe90b885744941462abfe0da49aaacc`.

[Aggregate JSON and matched holds](strategy-robustness-report.json)
