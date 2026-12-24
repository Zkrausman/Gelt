# Batch 18 · How stable was the low drawdown?

Train+Val · 2023-03-05 to 2025-09-10 · NOT_QUALIFIED · ROUTE_SHADOW_ONLY · tier3_locked: true

**80 of 80 neighbors** cleared both breakers and stayed below 15% maximum drawdown in all 12 cases. The margin varied substantially. The standalone ETF with $450 active breached the peak limit in every 2022 case.

The overlapping windows reuse the original observations. A local peak reset can only reduce or preserve the full-path drawdown. These slices locate losses in time and provide no independent qualification evidence.

## Full period · $225 crypto, $225 ETF, $50 cash

Lag adds one tradable session per sleeve. Neighbor counts exclude the center. The last column gives the largest drawdown among the 80 neighbors.

Venue | Cost | Lag | Center net % | Max DD % | Hard | Peak | Clear / 80 | Neighbor max DD %
---|---:|---:|---:|---:|---:|---:|---:|---:
coinbase | 1× | 0 | 97.162898 | 7.506672 | 0 | 0 | 80 | 11.629435
alpaca | 1× | 0 | 101.356455 | 7.548416 | 0 | 0 | 80 | 11.995440
coinbase | 1× | 1 | 99.284905 | 7.202827 | 0 | 0 | 80 | 9.034137
alpaca | 1× | 1 | 102.383785 | 7.200138 | 0 | 0 | 80 | 9.013225
coinbase | 2× | 0 | 92.779129 | 7.680996 | 0 | 0 | 80 | 12.816285
alpaca | 2× | 0 | 97.135810 | 7.723064 | 0 | 0 | 80 | 13.206180
coinbase | 2× | 1 | 94.927903 | 7.268683 | 0 | 0 | 80 | 9.433334
alpaca | 2× | 1 | 98.194125 | 7.265985 | 0 | 0 | 80 | 9.412081
coinbase | 3× | 0 | 88.417444 | 7.858358 | 0 | 0 | 80 | 14.241918
alpaca | 3× | 0 | 92.936760 | 7.900755 | 0 | 0 | 80 | 14.635810
coinbase | 3× | 1 | 90.582804 | 7.397445 | 0 | 0 | 80 | 10.150271
alpaca | 3× | 1 | 94.015870 | 7.332962 | 0 | 0 | 80 | 10.336681

## Rolling six months · center only

Each case has 737 daily starts. Each interval includes both opens. The two date ranges show the first occurrence of each extreme. Hard and peak columns sum episodes across overlapping windows.

Venue | Cost | Lag | Lowest net interval | Net % | Deepest drawdown interval | DD % | Hard | Peak
---|---:|---:|---|---:|---|---:|---:|---:
coinbase | 1× | 0 | 2023-04-04 to 2023-10-04 | -2.850116 | 2023-10-22 to 2024-04-22 | 7.506672 | 0 | 0
alpaca | 1× | 0 | 2023-04-04 to 2023-10-04 | -2.836283 | 2023-10-22 to 2024-04-22 | 7.548416 | 0 | 0
coinbase | 1× | 1 | 2023-04-04 to 2023-10-04 | -2.851024 | 2023-09-20 to 2024-03-20 | 7.202827 | 0 | 0
alpaca | 1× | 1 | 2023-04-04 to 2023-10-04 | -2.842695 | 2023-09-20 to 2024-03-20 | 7.200138 | 0 | 0
coinbase | 2× | 0 | 2023-04-04 to 2023-10-04 | -3.484070 | 2023-10-22 to 2024-04-22 | 7.680996 | 0 | 0
alpaca | 2× | 0 | 2023-04-04 to 2023-10-04 | -3.470270 | 2023-10-22 to 2024-04-22 | 7.723064 | 0 | 0
coinbase | 2× | 1 | 2023-04-04 to 2023-10-04 | -3.453999 | 2023-09-20 to 2024-03-20 | 7.268683 | 0 | 0
alpaca | 2× | 1 | 2023-04-04 to 2023-10-04 | -3.445691 | 2023-09-20 to 2024-03-20 | 7.265985 | 0 | 0
coinbase | 3× | 0 | 2023-04-04 to 2023-10-04 | -4.115413 | 2023-10-22 to 2024-04-22 | 7.858358 | 0 | 0
alpaca | 3× | 0 | 2023-04-04 to 2023-10-04 | -4.101647 | 2023-10-22 to 2024-04-22 | 7.900755 | 0 | 0
coinbase | 3× | 1 | 2023-04-04 to 2023-10-04 | -4.045184 | 2024-12-27 to 2025-06-27 | 7.397445 | 0 | 0
alpaca | 3× | 1 | 2023-04-04 to 2023-10-04 | -4.036896 | 2023-09-20 to 2024-03-20 | 7.332962 | 0 | 0

## 2022 · standalone macro6_lowvol_60

Active cap plus idle cash totals $500 at the start of the ETF replay. The 2022 baseline carries prior gains and positions. Breakers use account marks. This check cannot establish how the combined book would have performed in 2022.

Cap USD | Cost | Lag | Sleeve net % | Sleeve DD % | Account net % | Account DD % | Hard | Peak
---:|---:|---:|---:|---:|---:|---:|---:|---:
225 | 1× | 0 | 32.046955 | 23.949626 | 15.899594 | 14.381118 | 0 | 0
225 | 1× | 1 | 26.898288 | 24.403909 | 13.204453 | 14.339480 | 0 | 0
225 | 2× | 0 | 32.073308 | 24.108589 | 15.834496 | 14.435390 | 0 | 0
225 | 2× | 1 | 26.879283 | 24.574550 | 13.128364 | 14.395247 | 0 | 0
225 | 3× | 0 | 32.100155 | 24.269676 | 15.768831 | 14.490073 | 0 | 0
225 | 3× | 1 | 26.859914 | 24.747594 | 13.051606 | 14.451450 | 0 | 0
450 | 1× | 0 | 32.046955 | 23.949626 | 29.338277 | 22.583621 | 0 | 5
450 | 1× | 1 | 26.898288 | 24.403909 | 24.580847 | 22.940183 | 0 | 7
450 | 2× | 0 | 32.073308 | 24.108589 | 29.338106 | 22.724262 | 0 | 5
450 | 2× | 1 | 26.879283 | 24.574550 | 24.542359 | 23.090208 | 0 | 7
450 | 3× | 0 | 32.100155 | 24.269676 | 29.337932 | 22.866666 | 0 | 6
450 | 3× | 1 | 26.859914 | 24.747594 | 24.503202 | 23.242208 | 0 | 6

## Reading the data

In the [JSON report](batch18-volcap-lowvol-plateau.json), each case’s `rolling.rows` follows `windows` and `grid` follows `parameters`. Indices start at zero. Both use the shared column order of net %, maximum drawdown %, hard episodes and peak episodes. Percentages truncate to six decimals after exact comparisons. See the [frozen protocol](../specs/FLEET-698.md) for thresholds and timing.
