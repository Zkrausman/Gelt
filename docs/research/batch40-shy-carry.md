# Batch 40 · Did SHY beat idle cash during ETF vetoes?

**NOT_QUALIFIED · ROUTE_SHADOW_ONLY · tier3_locked: true**

**Keep idle cash as the control.** Every SHY rule earned less and had
a deeper maximum drawdown in 2022. All three earned slightly more in
Train+Val, where the entire comparison rests on one five-session veto.
Both venues saw the same ETF prices. Repeating that episode across costs
and crypto venues provides no independent evidence of repeatability.

## What drove the differences?

In 2022 the 251 ETF decisions included 196 equity vetoes and seven days
without a positive winner, counting the final forced exit date. At 2×,
immediate parking cut idle cash from 91.82% to 58.43% but lowered net
return from 6.989201% to 5.205801%. The account lost $8.92 relative to
cash, including $3.59 in SHY fees. The balance reflects price performance
and its effects on subsequent sizing. Waiting for five decisions reduced
round trips from eight to five and SHY fees to $2.24. Net still fell
1.317486 percentage points and maximum drawdown rose 0.577772 points.

The 632 Train+Val ETF sessions had five vetoes and no missing winners.
The three rules entered on October 26, October 30 and November 1, 2023.
All exited on November 2. At 2×, immediate parking added 0.087378 points
on each venue, about $0.44 on $500 after about $0.44 in SHY fees. At
3× the five-session rule added just 0.002919 points, about 1.5 cents.
There were no breaker trips. These are whole-account differences. The
frozen sizing rule can change subsequent trades as equity changes.

## Matched accounts

A is `idle_cash_0pct`, B is `shy_on_veto_immediate`, C is
`shy_on_veto_confirm_3d` and D is `shy_on_veto_confirm_5d`. The
[protocol](../specs/FLEET-810.md) fixes all four before replay.
Crypto stayed idle in 2022. Each venue resets on March 5, 2023 and
ends on September 10, 2025. Use adjusted SHY prices once, including
distributions. Charge 5 bp per ETF side and 25 bp per crypto side times
the cost tier. Reserve $50. Require $100 gross after ETF entry costs.

Net is cumulative. DD is maximum drawdown from peak equity. Calmar is
compound annual return divided by DD. Idle is total cash including the
reserve divided by total equity, summed over post-trade marks. Deltas
subtract A before rounding and use percentage points. RT counts completed
SHY positions. Trips counts account halts. The [JSON receipt](batch40-shy-carry.json)
keeps exact fractions, exact net differences and 12-place comparisons.

| Window or venue | Cost | Rule | Net % | Δ net | DD % | Δ DD | Calmar | RT | SHY fees $ | Idle % | Trips |
|---|---:|:---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| 2022 | 1× | A | 7.401397 | 0.000000 | 3.281633 | 0.000000 | 2.255401 | 0 | 0.000000 | 91.835253 | 0 |
| 2022 | 1× | B | 5.976393 | -1.425004 | 3.705767 | 0.424135 | 1.612727 | 8 | 1.796436 | 58.587539 | 0 |
| 2022 | 1× | C | 6.162324 | -1.239072 | 3.742572 | 0.460939 | 1.646548 | 6 | 1.346901 | 61.133497 | 0 |
| 2022 | 1× | D | 6.307705 | -1.093691 | 3.732260 | 0.450627 | 1.690050 | 5 | 1.122265 | 62.951397 | 0 |
| 2022 | 2× | A | 6.989201 | 0.000000 | 3.369248 | 0.000000 | 2.074410 | 0 | 0.000000 | 91.818659 | 0 |
| 2022 | 2× | B | 5.205801 | -1.783400 | 3.906283 | 0.537035 | 1.332674 | 8 | 3.591078 | 58.425954 | 0 |
| 2022 | 2× | C | 5.481502 | -1.507699 | 3.959253 | 0.590005 | 1.384479 | 6 | 2.692457 | 61.012036 | 0 |
| 2022 | 2× | D | 5.671715 | -1.317486 | 3.947019 | 0.577772 | 1.436962 | 5 | 2.243408 | 62.850311 | 0 |
| 2022 | 3× | A | 6.577417 | 0.000000 | 3.457292 | 0.000000 | 1.902477 | 0 | 0.000000 | 91.801998 | 0 |
| 2022 | 3× | B | 4.435979 | -2.141438 | 4.108702 | 0.651411 | 1.079655 | 8 | 5.383927 | 58.263103 | 0 |
| 2022 | 3× | C | 4.801360 | -1.776058 | 4.177537 | 0.720245 | 1.149328 | 6 | 4.036669 | 60.889813 | 0 |
| 2022 | 3× | D | 5.036360 | -1.541057 | 4.163189 | 0.705897 | 1.209736 | 5 | 3.363432 | 62.748671 | 0 |
| Coinbase | 1× | A | 99.453572 | 0.000000 | 5.192659 | 0.000000 | 6.060663 | 0 | 0.000000 | 63.960533 | 0 |
| Coinbase | 1× | B | 99.582421 | 0.128849 | 5.192659 | 0.000000 | 6.067144 | 1 | 0.222092 | 63.755154 | 0 |
| Coinbase | 1× | C | 99.531219 | 0.077646 | 5.192659 | 0.000000 | 6.064569 | 1 | 0.222014 | 63.879064 | 0 |
| Coinbase | 1× | D | 99.524791 | 0.071219 | 5.192659 | 0.000000 | 6.064245 | 1 | 0.221998 | 63.943224 | 0 |
| Coinbase | 2× | A | 94.769372 | 0.000000 | 5.329511 | 0.000000 | 5.673789 | 0 | 0.000000 | 63.472053 | 0 |
| Coinbase | 2× | B | 94.856751 | 0.087378 | 5.329511 | 0.000000 | 5.678133 | 1 | 0.443818 | 63.255930 | 0 |
| Coinbase | 2× | C | 94.824659 | 0.055287 | 5.329511 | 0.000000 | 5.676538 | 1 | 0.443663 | 63.382698 | 0 |
| Coinbase | 2× | D | 94.818247 | 0.048874 | 5.329511 | 0.000000 | 5.676219 | 1 | 0.443632 | 63.447776 | 0 |
| Coinbase | 3× | A | 89.253203 | 0.000000 | 5.582465 | 0.000000 | 5.152568 | 0 | 0.000000 | 62.804004 | 0 |
| Coinbase | 3× | B | 89.294541 | 0.041337 | 5.581221 | -0.001244 | 5.155713 | 1 | 0.665232 | 62.575602 | 0 |
| Coinbase | 3× | C | 89.262521 | 0.009318 | 5.582184 | -0.000280 | 5.153277 | 1 | 0.665000 | 62.704581 | 0 |
| Coinbase | 3× | D | 89.256123 | 0.002919 | 5.582377 | -0.000088 | 5.152790 | 1 | 0.664953 | 62.770827 | 0 |
| Alpaca | 1× | A | 101.201081 | 0.000000 | 5.204284 | 0.000000 | 6.134610 | 0 | 0.000000 | 64.792787 | 0 |
| Alpaca | 1× | B | 101.334672 | 0.133591 | 5.204284 | 0.000000 | 6.141279 | 1 | 0.222092 | 64.588194 | 0 |
| Alpaca | 1× | C | 101.302506 | 0.101425 | 5.204284 | 0.000000 | 6.139673 | 1 | 0.222014 | 64.712689 | 0 |
| Alpaca | 1× | D | 101.296078 | 0.094997 | 5.204284 | 0.000000 | 6.139352 | 1 | 0.221998 | 64.776535 | 0 |
| Alpaca | 2× | A | 96.535392 | 0.000000 | 5.384500 | 0.000000 | 5.702526 | 0 | 0.000000 | 64.316405 | 0 |
| Alpaca | 2× | B | 96.622771 | 0.087378 | 5.382040 | -0.002460 | 5.709410 | 1 | 0.443818 | 64.101065 | 0 |
| Alpaca | 2× | C | 96.590679 | 0.055287 | 5.382943 | -0.001556 | 5.706882 | 1 | 0.443663 | 64.227293 | 0 |
| Alpaca | 2× | D | 96.584266 | 0.048874 | 5.383124 | -0.001376 | 5.706376 | 1 | 0.443632 | 64.292051 | 0 |
| Alpaca | 3× | A | 92.089719 | 0.000000 | 5.694804 | 0.000000 | 5.184627 | 0 | 0.000000 | 63.787692 | 0 |
| Alpaca | 3× | B | 92.131056 | 0.041337 | 5.693547 | -0.001257 | 5.187711 | 1 | 0.665232 | 63.560920 | 0 |
| Alpaca | 3× | C | 92.099037 | 0.009318 | 5.694520 | -0.000283 | 5.185322 | 1 | 0.665000 | 63.689023 | 0 |
| Alpaca | 3× | D | 92.092638 | 0.002919 | 5.694715 | -0.000089 | 5.184845 | 1 | 0.664953 | 63.754767 | 0 |
