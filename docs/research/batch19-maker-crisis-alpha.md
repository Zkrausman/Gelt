# Batch 19 · Maker entries and crisis sizing

**NOT_QUALIFIED · ROUTE_SHADOW_ONLY · tier3_locked: true**

Pinned Train+Val through 2025-09-10 UTC. These are separate $500 simulations. Returns include modeled fees. The [protocol](../specs/FLEET-705.md) fixes the assumptions and the [JSON](batch19-maker-crisis-alpha.json) records the inputs and individual offsets.

## Maker limits · BTC/USD and ETH/USD

- At 70% conditional fills, mean maker net beat next-open taker in 0 of 6 venue and cost cases.
- At 85% conditional fills, mean maker net beat next-open taker in 0 of 6 venue and cost cases.
- At 100% conditional fills, mean maker net beat next-open taker in 6 of 6 venue and cost cases.

The 100% case is hypothetical. A daily low cannot establish queue priority, maker status or an actual fill. A few missed trades can dominate modeled fee savings. Offsets reuse the same opportunities and are not independent samples.

From 2023-03-05, crypto_55_20_volcap has $225 active and $275 idle. One bid per new signal sits 10 bp below the observed open for that day. Only a strictly lower low qualifies. A miss skips the signal. The FLEET-657 model uses 15 bp maker entry, 25 bp taker entry and 25 bp exits before stress. Account drawdown uses daily closing marks.

### Next-open taker control

Venue | Cost | Entries | Fees USD | Net % | DD % | Hard | Peak
---|---:|---:|---:|---:|---:|---:|---:
coinbase | 1× | 9 | 10.917700 | 64.110912 | 9.944990 | 0 | 0
coinbase | 2× | 9 | 21.767469 | 61.673845 | 10.590388 | 0 | 0
coinbase | 3× | 9 | 32.549914 | 59.252075 | 11.243271 | 0 | 0
alpaca | 1× | 8 | 9.846108 | 68.345169 | 8.430856 | 0 | 0
alpaca | 2× | 8 | 19.629615 | 66.111396 | 8.714032 | 0 | 0
alpaca | 3× | 8 | 29.351086 | 63.891912 | 8.998822 | 0 | 0

### Conditional maker sensitivity

Each row averages 20 deterministic offsets. Fills are whole orders on each path. Fee effect reprices identical limit fills at taker fees. The comparison to next-open taker also includes entry price and missed signals. Deltas are percentage points. H/P sums floor and peak episodes across offsets.

Venue | Cost | Fill % | Crossed / bids | Mean fills | Mean fees USD | Mean net % | Net range % | vs taker | Fee effect | Worst DD % | H/P | Paths tripped / 20
---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:
coinbase | 1× | 70 | 9/9 | 63/10 | 6.242008 | 45.573177 | 4.446961 to 75.543983 | -18.537735 | 0.340850 | 15.921946 | 0/2 | 2
coinbase | 1× | 85 | 9/9 | 153/20 | 7.579486 | 55.331246 | 24.023302 to 72.243940 | -8.779665 | 0.414875 | 13.795353 | 0/0 | 0
coinbase | 1× | 100 | 9/9 | 9 | 8.916964 | 65.089316 | 65.089316 to 65.089316 | 0.978403 | 0.488900 | 9.701856 | 0/0 | 0
coinbase | 2× | 70 | 9/9 | 63/10 | 12.459058 | 44.207568 | 3.288918 to 74.162487 | -17.466276 | 0.676500 | 16.599112 | 0/4 | 2
coinbase | 2× | 85 | 9/9 | 153/20 | 15.128566 | 53.669070 | 22.607080 to 70.695727 | -8.004774 | 0.823404 | 14.466516 | 0/0 | 0
coinbase | 2× | 100 | 9/9 | 9 | 17.798074 | 63.130572 | 63.130572 to 63.130572 | 1.456727 | 0.970309 | 10.222115 | 0/0 | 0
coinbase | 3× | 70 | 9/9 | 63/10 | 18.651289 | 42.847445 | 2.136257 to 72.785117 | -16.404630 | 1.007014 | 17.277397 | 0/2 | 2
coinbase | 3× | 85 | 9/9 | 153/20 | 22.647410 | 52.013597 | 21.197012 to 69.152137 | -7.238477 | 1.225668 | 15.141261 | 0/3 | 3
coinbase | 3× | 100 | 9/9 | 9 | 26.643532 | 61.179750 | 61.179750 to 61.179750 | 1.927675 | 1.444322 | 10.747487 | 0/0 | 0
alpaca | 1× | 70 | 8/8 | 28/5 | 5.647997 | 48.479697 | 8.596122 to 79.648989 | -19.865471 | 0.312323 | 12.672263 | 0/0 | 0
alpaca | 1× | 85 | 8/8 | 34/5 | 6.858190 | 58.860865 | 28.127862 to 76.387146 | -9.484304 | 0.380241 | 10.913160 | 0/0 | 0
alpaca | 1× | 100 | 8/8 | 8 | 8.068383 | 69.242032 | 69.242032 to 69.242032 | 0.896863 | 0.448160 | 8.362291 | 0/0 | 0
alpaca | 2× | 70 | 8/8 | 28/5 | 11.272812 | 47.228427 | 7.601499 to 78.430992 | -18.882969 | 0.619815 | 13.261852 | 0/0 | 0
alpaca | 2× | 85 | 8/8 | 34/5 | 13.688131 | 57.337501 | 26.875239 to 75.002279 | -8.773895 | 0.754586 | 11.458748 | 0/0 | 0
alpaca | 2× | 100 | 8/8 | 8 | 16.103449 | 67.446574 | 67.446574 to 67.446574 | 1.335177 | 0.889357 | 8.610650 | 0/0 | 0
alpaca | 3× | 70 | 8/8 | 28/5 | 16.874577 | 45.982299 | 6.611770 to 77.216634 | -17.909613 | 0.922537 | 13.852308 | 0/0 | 0
alpaca | 3× | 85 | 8/8 | 34/5 | 20.489983 | 55.820425 | 25.628280 to 73.621549 | -8.071487 | 1.123109 | 12.007252 | 0/0 | 0
alpaca | 3× | 100 | 8/8 | 8 | 24.105388 | 65.658551 | 65.658551 to 65.658551 | 1.766638 | 1.323680 | 8.860288 | 0/0 | 0

## SPY volatility and macro6_lowvol_60

- At the $225 cap, 3 of 3 scaled 2022 cases stayed below 10% account DD with zero breaker trips.
- At the $450 cap, 0 of 3 scaled 2022 cases stayed below 10% account DD with zero breaker trips.

Scale to half the cap above the prior 252 observations’ 90th percentile of 20-session SPY volatility and one quarter above the 99th. The $225 quarter target cannot fund a $100 entry and therefore goes to cash. The $450 quarter target can. The comparison includes this floor effect. ETF fees start at 5 bp per side.

Each account starts with the cap plus idle cash. Marks use ETF opens carried over closures. H/P counts episodes at ≤$425 or ≥15% peak loss without interrupting the path. The 2022 slice carries prior gains and positions. Its first mark is the year-end baseline. The common window starts flat. No combination with the crypto book is implied.

Changes are scaled minus baseline in percentage points. Fees are dollars. Counts of blocked buys include repeated below-floor targets. Displays truncate to six decimal places after exact comparisons.

### 2022 bear check · 2021-12-31 to 2022-12-31

Half-cap sessions 54, quarter-cap sessions 34.

Cap USD | Cost | Base net % | Scaled net % | Δ net | Base DD % | Scaled DD % | Δ DD | Base H/P | Scaled H/P | Base fees | Scaled fees | Base / scaled sides | Blocked buys
---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:
225 | 1× | 15.899594 | 12.493781 | -3.405813 | 14.381118 | 6.890677 | -7.490441 | 0/0 | 0/0 | 0.728341 | 1.738471 | 6/24 | 34
225 | 2× | 15.834496 | 12.220242 | -3.614254 | 14.435390 | 6.937997 | -7.497393 | 0/0 | 0/0 | 1.455954 | 3.475205 | 6/24 | 34
225 | 3× | 15.768831 | 11.944522 | -3.824308 | 14.490073 | 6.985823 | -7.504249 | 0/0 | 0/0 | 2.182841 | 5.210206 | 6/24 | 34
450 | 1× | 29.338277 | 23.430134 | -5.908142 | 22.583621 | 11.515838 | -11.067782 | 0/5 | 0/0 | 1.456682 | 2.801264 | 6/24 | 0
450 | 2× | 29.338106 | 23.131214 | -6.206891 | 22.724262 | 11.629591 | -11.094670 | 0/5 | 0/0 | 2.911909 | 5.599730 | 6/24 | 0
450 | 3× | 29.337932 | 22.827627 | -6.510305 | 22.866666 | 11.745255 | -11.121410 | 0/6 | 0/0 | 4.365683 | 8.395402 | 6/24 | 0

### Full ETF history · 2020-07-27 to 2025-09-10

Half-cap sessions 121, quarter-cap sessions 67.

Cap USD | Cost | Base net % | Scaled net % | Δ net | Base DD % | Scaled DD % | Δ DD | Base H/P | Scaled H/P | Base fees | Scaled fees | Base / scaled sides | Blocked buys
---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:
225 | 1× | 60.785613 | 47.247608 | -13.538005 | 14.381118 | 6.890677 | -7.490441 | 0/0 | 0/0 | 16.352044 | 18.130515 | 144/181 | 67
225 | 2× | 57.486475 | 43.599716 | -13.886759 | 14.435390 | 6.937997 | -7.497393 | 0/0 | 0/0 | 32.687752 | 36.242918 | 144/181 | 67
225 | 3× | 54.190632 | 39.955466 | -14.235165 | 14.490073 | 6.985823 | -7.504249 | 0/0 | 0/0 | 49.007149 | 54.337236 | 144/181 | 67
450 | 1× | 121.571226 | 99.697147 | -21.874079 | 22.583621 | 11.515838 | -11.067782 | 0/6 | 0/0 | 32.704088 | 35.124157 | 144/182 | 0
450 | 2× | 114.972951 | 92.626026 | -22.346925 | 22.724262 | 11.629591 | -11.094670 | 0/6 | 0/0 | 65.375504 | 70.213224 | 144/182 | 0
450 | 3× | 108.381264 | 85.561965 | -22.819298 | 22.866666 | 11.745255 | -11.121410 | 0/11 | 0/0 | 98.014299 | 105.267256 | 144/182 | 0

### Common window · 2023-03-05 to 2025-09-10

Half-cap sessions 55, quarter-cap sessions 29.

Cap USD | Cost | Base net % | Scaled net % | Δ net | Base DD % | Scaled DD % | Δ DD | Base H/P | Scaled H/P | Base fees | Scaled fees | Base / scaled sides | Blocked buys
---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:
225 | 1× | 32.563704 | 24.008690 | -8.555013 | 6.222517 | 6.222517 | 0.000000 | 0/0 | 0/0 | 11.708925 | 12.697943 | 104/122 | 29
225 | 2× | 30.136201 | 21.387756 | -8.748445 | 6.460279 | 6.460279 | 0.000000 | 0/0 | 0/0 | 23.373334 | 25.350382 | 104/122 | 29
225 | 3× | 27.722871 | 18.781188 | -8.941683 | 6.695744 | 6.735125 | 0.039381 | 0/0 | 0/0 | 34.991641 | 37.955733 | 104/122 | 29
450 | 1× | 65.127408 | 51.217791 | -13.909616 | 12.133893 | 12.133893 | 0.000000 | 0/0 | 0/0 | 23.417851 | 24.938340 | 104/122 | 0
450 | 2× | 60.272403 | 46.065788 | -14.206614 | 12.616416 | 12.616416 | 0.000000 | 0/0 | 0/0 | 46.746668 | 49.786127 | 104/122 | 0
450 | 3× | 55.445743 | 40.942428 | -14.503315 | 13.095902 | 13.095902 | 0.000000 | 0/0 | 0/0 | 69.983283 | 74.540195 | 104/122 | 0
