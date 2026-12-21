# Which daily rules beat holding BTC and ETH?

**SMA led BTC at +94.26% versus −2.49% for holding. The 150-close
breakout led ETH at +49.81% versus −59.28%.** Both retained the lead
at double slippage. Much of the advantage came from avoiding losses.
Every active rule lagged holding in 2023 and 2024 on both assets at
baseline. ETH ROC beat holding despite losing 56.63%, then lost the
comparison under stress. No rule won in every year.

These are daily research variants on real historical bars, with modeled
fills. **All exact native qualifications remain NOT_PROVED.** Historical
data was already available when the [protocol](../specs/FLEET-519.md)
was frozen in 1fd2231 before scoring. No tuning or prospective holdout claim.

## Reading the results

Each row compounds five independent $10,000 calendar folds from Jan 1,
2022 through Dec 20, 2026 UTC. Holding buys once **per fold** and exits
at the scheduled final close, just like each active book closes for
reset. This differs from a single uninterrupted investment. 2021 supplies
warm-up. The baseline year tables show net returns, including partial 2026.

[Alpaca's lowest volume tier](https://docs.alpaca.markets/us/docs/crypto-trading)
lists 15 bp maker and 25 bp taker. Assume no maker fills, charge taker
on every side plus 5 bp adverse slippage or 10 bp under stress. No
depth, impact, latency or capacity proof. Use opens with signals through
two date labels earlier, allowing a full day after the signal bar ends.
The archive does not establish initial publication or revisions.

Turns sum traded notional divided by pretrade equity. Win counts positive
days including flat days in the denominator. Vol and Sharpe annualize
daily samples on 365 days. Max DD uses closing marks including initial
cash. Bull, bear and chop compound noncontiguous days by lagged 60-day
change above 15%, below −15%, or between. Costs stay on execution days.
Displayed numbers round to two places. Comparisons use exact wealth.


### BTC/USD · taker25-slip5

|Daily rule|Net %|Vol %|Sharpe|Max DD %|Turns|Win %|vs hold|Bull %|Bear %|Chop %|
|---|---:|---:|---:|---:|---:|---:|:---|---:|---:|---:|
|hold|-2.49|51.29|0.25|66.99|10.00|49.42|tie|130.58|-36.60|-33.30|
|brk150|23.67|11.88|0.42|20.25|105.97|2.70|beat|37.61|0.00|-10.13|
|momentum7|6.44|6.28|0.23|6.57|18.00|0.72|beat|10.90|-0.89|-3.16|
|roc9|-25.93|32.96|-0.02|54.95|279.93|23.53|lose|26.96|-35.29|-9.84|
|sma|94.26|32.57|0.57|40.90|25.99|24.74|beat|136.98|12.55|-27.17|
|donchian|53.48|30.42|0.44|42.48|51.99|20.55|beat|101.95|3.90|-26.85|
|voltrend|61.81|28.46|0.48|40.41|38.33|24.68|beat|103.65|9.20|-27.24|

Bull, bear and chop days respectively 501, 419, 895.

|Year|Hold %|BRK150 %|Momentum %|ROC %|SMA %|Donchian %|Vol trend %|
|---|---:|---:|---:|---:|---:|---:|---:|
|2022|-64.45|0.00|-4.02|-50.04|-16.78|-41.71|-15.39|
|2023|154.27|13.72|1.20|58.35|57.99|75.61|45.44|
|2024|119.78|24.24|5.82|49.58|82.91|77.02|62.14|
|2025|-6.87|-10.07|0.00|-31.40|16.09|-18.64|16.02|
|2026|-47.29|-2.66|3.55|-8.76|-30.41|4.11|-30.10|

### BTC/USD · taker25-slip10

|Daily rule|Net %|Vol %|Sharpe|Max DD %|Turns|Win %|vs hold|Bull %|Bear %|Chop %|
|---|---:|---:|---:|---:|---:|---:|:---|---:|---:|---:|
|hold|-2.98|51.29|0.25|66.99|10.00|49.37|tie|130.12|-36.79|-33.30|
|brk150|17.28|11.90|0.33|21.00|105.95|2.70|beat|31.68|0.00|-10.94|
|momentum7|5.49|6.28|0.20|6.57|17.99|0.72|beat|10.12|-0.99|-3.25|
|roc9|-35.61|32.97|-0.10|56.24|279.86|23.36|lose|23.02|-37.64|-16.06|
|sma|91.75|32.57|0.56|41.11|25.99|24.63|beat|136.04|12.43|-27.75|
|donchian|49.55|30.43|0.42|42.71|51.97|20.39|beat|100.64|3.69|-28.12|
|voltrend|58.74|28.46|0.47|40.65|38.32|24.57|beat|101.90|9.08|-27.92|

Bull, bear and chop days respectively 501, 419, 895.

### ETH/USD · taker25-slip5

|Daily rule|Net %|Vol %|Sharpe|Max DD %|Turns|Win %|vs hold|Bull %|Bear %|Chop %|
|---|---:|---:|---:|---:|---:|---:|:---|---:|---:|---:|
|hold|-59.28|68.64|0.08|74.01|10.00|50.36|tie|36.52|-40.90|-49.53|
|brk150|49.81|10.48|0.83|9.71|75.98|2.20|beat|38.26|0.00|8.35|
|momentum7|-12.02|8.65|-0.26|17.95|29.99|0.99|beat|-10.21|-3.57|1.61|
|roc9|-56.63|46.14|-0.14|61.95|293.93|23.25|beat|-21.44|-18.77|-32.04|
|sma|28.34|41.21|0.33|52.07|25.99|23.64|beat|19.60|5.95|1.28|
|donchian|-60.64|37.76|-0.31|72.56|57.99|15.76|lose|-22.70|-8.85|-44.15|
|voltrend|29.55|29.64|0.32|39.11|39.72|23.42|beat|12.79|4.13|10.30|

Bull, bear and chop days respectively 568, 600, 647.

|Year|Hold %|BRK150 %|Momentum %|ROC %|SMA %|Donchian %|Vol trend %|
|---|---:|---:|---:|---:|---:|---:|---:|
|2022|-67.68|0.00|-3.34|-54.99|-47.45|-42.26|-33.30|
|2023|89.63|6.33|0.88|20.75|28.31|47.80|21.78|
|2024|45.24|20.88|-4.02|32.64|19.17|-4.39|20.97|
|2025|-11.38|14.98|-5.34|-18.56|44.15|-31.91|24.94|
|2026|-48.38|1.37|-0.70|-26.13|10.80|-29.16|5.53|

### ETH/USD · taker25-slip10

|Daily rule|Net %|Vol %|Sharpe|Max DD %|Turns|Win %|vs hold|Bull %|Bear %|Chop %|
|---|---:|---:|---:|---:|---:|---:|:---|---:|---:|---:|
|hold|-59.48|68.64|0.08|74.01|10.00|50.36|tie|36.25|-41.05|-49.55|
|brk150|44.22|10.48|0.75|10.07|75.96|2.20|beat|33.98|0.00|7.65|
|momentum7|-13.33|8.66|-0.29|18.44|29.98|0.99|beat|-10.93|-3.86|1.21|
|roc9|-62.56|46.15|-0.20|66.00|293.85|23.20|lose|-25.01|-22.73|-35.39|
|sma|26.68|41.21|0.32|52.19|25.99|23.58|beat|19.00|5.79|0.62|
|donchian|-61.77|37.75|-0.32|73.31|57.97|15.76|lose|-23.54|-9.17|-44.95|
|voltrend|27.01|29.65|0.31|39.41|39.71|23.25|beat|11.66|4.03|9.34|

Bull, bear and chop days respectively 568, 600, 647.

## Coverage and evidence limits

[Alpaca US bars](https://docs.alpaca.markets/us/reference/cryptobars-1)
returned HTTP 200 anonymously at 2026-12-21T04:23:33.890844Z. Requested
both pairs from 2009-01-01 through 2026-12-20T23:59:59Z inclusive, 1Day
ascending, limit 10,000 total. One page, null next token. No earlier
bars returned. Both series start 2021-01-01 and end 2026-12-20, each
2,180 completed UTC days, zero missing, duplicate or invalid OHLCV rows.
This is the history returned for this feed and query. No claim of
complete venue coverage, redistribution rights or unchanging vendor history.
Keep inputs and exports private for local offline research.

|Evidence|SHA-256|
|---|---|
|Raw two-symbol response|190c1b127bf8ab61eb9437ae9cb4515d4d41ac1906b619df8eb0121c92540e86|
|Leaderboard v1 with daily curves|0077d176b169f706aa4d59bb0599e624f73569571921c554c45ee2c80a65fa68|
|Exact curve companion|d5c9b2d22d93f73dbbbb6e54e183383bba4834743c6b2b1ad492e44b205f8f53|
|BTC daily replay tape|11e65adee8ba0029359794ae03b00ea855ad2e5e83645b372a8ab4286e76b5a2|
|FLEET-514 replay export|7427f2a61aa457edda34d7ded46e5ad3597af4182a18942acf78449f6330108e|

FLEET-499 rejected both synthetic-only intake packets with
`native_config_required`. Its native BTC example rejected 1Day with
`missing_or_invalid_bar` and ETH with `invalid_native_tape`. Diagnostic
plan dates are invented for these negative controls. No hourly tape was
fabricated. FLEET-514 requires BTC and rejected both packets with
`tape rights mismatch`. The separate BRK150 replay used all BTC days,
modeled knowledge at end plus one minute, invented PASS and synthetic
execution. Its lifecycle is neither the scored portfolio nor live evidence.
