# BTC and ETH portfolio replay

**No blend preserved BTC SMA's net return while cutting its drawdown at both costs.**
All three reduced its drawdown. All three had larger drawdowns than ETH BRK150.
The fixed and volatility-sized thirds both improved on BTC BRK150 in return
and drawdown at both costs. The extra protection from volatility sizing
versus fixed thirds cost substantial return.

A is BTC SMA 20/100 and B is ETH BRK150, both ROBUST_PLATEAU in #341.
C is BTC BRK150, rated MIXED. Hold splits BTC and ETH equally. AB starts
50/50 and ABC starts in thirds. Vol uses the same thirds with #342's
20-return, 40% annual volatility target per sleeve, capped at 100% and
zero at zero volatility. It does not target portfolio volatility.

Each year starts with $10,000 split among isolated books. Weights drift.
Cash stays in its book. No cross-book netting or fitting. The 2,180 Alpaca
daily bars per asset include 2021 warmup and 1,815 scored days through
December 20, 2026. Decisions use closes through D−2 at open D. Final close
sales include costs and any dust remains marked. Each fill incurs 25 bp
taker plus adverse slippage. The $10 minimum and receipt floors apply
independently. Combined returns compound across resets with a continuous peak.

Volatility and zero-rate Sharpe use daily returns and 365 days. DD is peak
drawdown magnitude, turnover is cumulative gross traded / pretrade NAV,
cash is mean closing cash share. Bull, bear and chop compound only days
in each BTC regime (60-day change through D−2 above +15%, below −15%,
or otherwise). A dash means unavailable. Correlations use daily net returns.

The strategies were positively correlated. Both breakouts spent most of
the period in cash. All blends gained most in bull conditions and lost
in chop. Flat breakout bear returns offer little evidence of downside
protection while invested. These are retrospective comparisons on reused
history and confer no Paper qualification.

## taker25-slip5

### Combined

Bull/bear/chop days 501/419/895. Pearson A–B 0.19, A–C 0.37, B–C 0.34.

|Book|Net %|Vol %|Sharpe|DD %|Turnover ×|Cash %|Bull %|Bear %|Chop %|
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
|A|94.26|32.57|0.57|40.90|25.99|50.69|136.98|12.55|-27.17|
|B|49.81|10.48|0.83|9.71|75.98|95.98|39.59|0.00|7.32|
|C|23.67|11.88|0.42|20.25|105.97|94.82|37.61|0.00|-10.13|
|Hold|-34.84|56.73|0.13|68.94|10.00|0.28|124.45|-34.28|-55.82|
|AB|81.61|18.97|0.73|24.30|47.02|71.90|88.34|6.09|-9.11|
|ABC|62.41|15.03|0.72|19.72|65.08|79.07|70.93|4.13|-8.75|
|Vol|43.51|12.68|0.64|18.63|57.94|81.91|53.36|3.01|-9.16|

### 2022

Bull/bear/chop days 17/189/159. Pearson A–B —, A–C —, B–C —.

|Book|Net %|Vol %|Sharpe|DD %|Turnover ×|Cash %|Bull %|Bear %|Chop %|
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
|A|-16.78|12.94|-1.35|18.43|2.00|92.88|-5.42|0.00|-12.01|
|B|0.00|0.00|—|0.00|0.00|100.00|0.00|0.00|0.00|
|C|0.00|0.00|—|0.00|0.00|100.00|0.00|0.00|0.00|
|Hold|-66.07|72.50|-1.12|68.93|2.00|0.27|-11.40|-15.44|-54.71|
|AB|-8.39|6.20|-1.38|9.31|0.95|96.60|-2.71|0.00|-5.84|
|ABC|-5.59|4.08|-1.39|6.23|0.63|97.76|-1.81|0.00|-3.85|
|Vol|-5.13|3.66|-1.42|5.70|0.79|98.05|-1.88|0.00|-3.31|

### 2023

Bull/bear/chop days 187/19/159. Pearson A–B 0.16, A–C 0.31, B–C 0.39.

|Book|Net %|Vol %|Sharpe|DD %|Turnover ×|Cash %|Bull %|Bear %|Chop %|
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
|A|57.99|39.40|1.35|23.55|6.00|28.22|56.82|0.00|0.74|
|B|6.33|10.86|0.62|6.22|31.99|93.70|6.33|0.00|0.00|
|C|13.72|12.21|1.11|8.53|53.99|88.77|16.12|0.00|-2.07|
|Hold|121.95|43.42|2.05|21.86|2.00|0.27|59.54|6.24|30.95|
|AB|32.16|22.76|1.34|13.67|17.03|57.42|31.59|0.00|0.43|
|ABC|26.01|17.37|1.42|10.26|28.71|67.32|26.47|0.00|-0.37|
|Vol|20.19|14.71|1.32|9.91|24.18|72.30|20.58|0.00|-0.32|

### 2024

Bull/bear/chop days 163/6/197. Pearson A–B 0.28, A–C 0.46, B–C 0.42.

|Book|Net %|Vol %|Sharpe|DD %|Turnover ×|Cash %|Bull %|Bear %|Chop %|
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
|A|82.91|48.16|1.49|34.35|8.00|25.41|60.28|12.90|1.07|
|B|20.88|14.27|1.39|3.93|25.99|93.17|20.88|0.00|0.00|
|C|24.24|22.13|1.09|8.89|35.99|89.34|23.87|0.00|0.30|
|Hold|82.51|55.39|1.36|35.50|2.00|0.27|66.23|8.93|0.79|
|AB|51.89|29.02|1.58|20.44|15.28|55.66|42.30|6.24|0.47|
|ABC|42.67|24.44|1.57|15.70|21.52|65.80|36.61|4.22|0.21|
|Vol|32.80|19.75|1.53|13.41|20.09|72.89|29.30|3.10|-0.38|

### 2025

Bull/bear/chop days 59/71/235. Pearson A–B 0.05, A–C 0.26, B–C 0.20.

|Book|Net %|Vol %|Sharpe|DD %|Turnover ×|Cash %|Bull %|Bear %|Chop %|
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
|A|16.09|27.13|0.69|17.63|6.00|42.47|-3.08|0.00|19.78|
|B|14.98|13.53|1.10|8.61|12.00|95.07|7.14|0.00|7.32|
|C|-10.07|7.49|-1.38|13.04|14.00|96.44|-1.71|0.00|-8.51|
|Hold|-9.13|53.89|0.09|42.86|2.00|0.27|-3.24|-15.31|10.89|
|AB|15.54|15.81|0.99|12.78|8.65|67.49|1.42|0.00|13.92|
|ABC|7.00|11.99|0.62|11.21|10.22|76.21|0.46|0.00|6.51|
|Vol|5.92|11.14|0.57|9.90|9.28|77.34|-0.10|0.00|6.03|

### 2026

Bull/bear/chop days 75/134/145. Pearson A–B 0.32, A–C 0.09, B–C 0.39.

|Book|Net %|Vol %|Sharpe|DD %|Turnover ×|Cash %|Bull %|Bear %|Chop %|
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
|A|-30.41|22.32|-1.56|34.07|4.00|64.97|2.86|-0.32|-32.14|
|B|1.37|6.50|0.25|3.60|6.00|98.02|1.37|0.00|0.00|
|C|-2.66|2.44|-1.13|2.66|2.00|99.72|-2.66|0.00|0.00|
|Hold|-47.83|54.26|-0.96|58.04|2.00|0.28|-1.28|-20.71|-33.36|
|AB|-14.52|11.81|-1.31|16.83|5.11|82.71|1.94|-0.14|-16.03|
|ABC|-10.57|7.90|-1.42|12.19|3.99|88.57|0.29|-0.09|-10.75|
|Vol|-10.52|7.42|-1.51|12.15|3.61|89.20|0.35|-0.09|-10.75|


## taker25-slip10

### Combined

Bull/bear/chop days 501/419/895. Pearson A–B 0.19, A–C 0.37, B–C 0.34.

|Book|Net %|Vol %|Sharpe|DD %|Turnover ×|Cash %|Bull %|Bear %|Chop %|
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
|A|91.75|32.57|0.56|41.11|25.99|50.69|136.04|12.43|-27.75|
|B|44.22|10.48|0.75|10.07|75.96|95.98|35.19|0.00|6.68|
|C|17.28|11.90|0.33|21.00|105.95|94.82|31.68|0.00|-10.94|
|Hold|-35.16|56.73|0.13|68.97|10.00|0.28|124.01|-34.48|-55.82|
|AB|77.42|19.00|0.70|24.63|46.96|71.85|85.43|6.06|-9.79|
|ABC|57.31|15.07|0.68|20.03|64.93|79.01|66.89|4.11|-9.46|
|Vol|39.43|12.70|0.59|18.90|57.88|81.88|50.14|2.98|-9.82|

### 2022

Bull/bear/chop days 17/189/159. Pearson A–B —, A–C —, B–C —.

|Book|Net %|Vol %|Sharpe|DD %|Turnover ×|Cash %|Bull %|Bear %|Chop %|
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
|A|-16.86|12.93|-1.36|18.48|2.00|92.88|-5.47|0.00|-12.05|
|B|0.00|0.00|—|0.00|0.00|100.00|0.00|0.00|0.00|
|C|0.00|0.00|—|0.00|0.00|100.00|0.00|0.00|0.00|
|Hold|-66.10|72.50|-1.12|68.93|2.00|0.27|-11.40|-15.52|-54.71|
|AB|-8.43|6.20|-1.39|9.33|0.95|96.60|-2.74|0.00|-5.86|
|ABC|-5.62|4.08|-1.40|6.24|0.63|97.77|-1.82|0.00|-3.87|
|Vol|-5.16|3.65|-1.43|5.72|0.79|98.05|-1.90|0.00|-3.33|

### 2023

Bull/bear/chop days 187/19/159. Pearson A–B 0.15, A–C 0.32, B–C 0.39.

|Book|Net %|Vol %|Sharpe|DD %|Turnover ×|Cash %|Bull %|Bear %|Chop %|
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
|A|57.51|39.40|1.35|23.71|6.00|28.22|56.66|0.00|0.54|
|B|4.64|10.86|0.47|6.55|31.98|93.70|4.64|0.00|0.00|
|C|10.69|12.22|0.89|9.49|53.97|88.77|13.42|0.00|-2.41|
|Hold|121.73|43.42|2.05|21.86|2.00|0.27|59.46|6.18|30.95|
|AB|31.08|22.81|1.30|13.84|16.99|57.29|30.65|0.00|0.32|
|ABC|24.28|17.44|1.33|10.57|28.61|67.15|24.96|0.00|-0.54|
|Vol|18.76|14.75|1.24|10.19|24.13|72.21|19.35|0.00|-0.49|

### 2024

Bull/bear/chop days 163/6/197. Pearson A–B 0.28, A–C 0.46, B–C 0.42.

|Book|Net %|Vol %|Sharpe|DD %|Turnover ×|Cash %|Bull %|Bear %|Chop %|
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
|A|82.18|48.16|1.48|34.48|8.00|25.41|60.12|12.85|0.82|
|B|19.32|14.27|1.30|3.98|25.99|93.17|19.32|0.00|0.00|
|C|22.02|22.13|1.01|9.02|35.98|89.34|21.72|0.00|0.25|
|Hold|82.33|55.39|1.36|35.50|2.00|0.27|66.06|8.93|0.79|
|AB|50.75|29.08|1.55|20.61|15.26|55.56|41.48|6.23|0.30|
|ABC|41.17|24.49|1.53|15.87|21.48|65.70|35.36|4.22|0.07|
|Vol|31.47|19.77|1.48|13.57|20.08|72.84|28.21|3.09|-0.53|

### 2025

Bull/bear/chop days 59/71/235. Pearson A–B 0.05, A–C 0.26, B–C 0.21.

|Book|Net %|Vol %|Sharpe|DD %|Turnover ×|Cash %|Bull %|Bear %|Chop %|
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
|A|15.74|27.13|0.67|17.71|6.00|42.47|-3.13|0.00|19.48|
|B|14.30|13.53|1.05|8.84|11.99|95.07|7.14|0.00|6.68|
|C|-10.70|7.55|-1.46|13.47|13.99|96.44|-1.90|0.00|-8.97|
|Hold|-9.22|53.89|0.09|42.86|2.00|0.27|-3.29|-15.35|10.89|
|AB|15.02|15.82|0.96|12.92|8.65|67.49|1.39|0.00|13.44|
|ABC|6.45|12.01|0.58|11.37|10.22|76.19|0.38|0.00|6.04|
|Vol|5.43|11.15|0.53|10.02|9.28|77.34|-0.18|0.00|5.62|

### 2026

Bull/bear/chop days 75/134/145. Pearson A–B 0.32, A–C 0.09, B–C 0.39.

|Book|Net %|Vol %|Sharpe|DD %|Turnover ×|Cash %|Bull %|Bear %|Chop %|
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
|A|-30.55|22.32|-1.57|34.16|4.00|64.97|2.76|-0.37|-32.17|
|B|1.07|6.51|0.20|3.65|6.00|98.02|1.07|0.00|0.00|
|C|-2.76|2.49|-1.15|2.76|2.00|99.72|-2.76|0.00|0.00|
|Hold|-47.89|54.26|-0.97|58.04|2.00|0.28|-1.28|-20.79|-33.36|
|AB|-14.74|11.82|-1.33|17.02|5.11|82.71|1.72|-0.16|-16.05|
|ABC|-10.75|7.90|-1.44|12.35|3.99|88.58|0.11|-0.11|-10.76|
|Vol|-10.68|7.43|-1.53|12.29|3.61|89.21|0.19|-0.11|-10.76|

Source page SHA-256 `190c1b127bf8ab61eb9437ae9cb4515d4d41ac1906b619df8eb0121c92540e86`. See [protocol](../specs/FLEET-528.md).
