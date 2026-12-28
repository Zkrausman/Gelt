# Batch 41 · Does weekly ETF switching pay for itself?

**NOT_QUALIFIED · ROUTE_SHADOW_ONLY · tier3_locked: true**

**Keep the daily control.** Weekly switching saved ETF fees in all 27
matched comparisons. Every weekly rule also earned less and drew down
more in all three 2022 cost tiers. That year offered just one direct
rotation, so the schedules changed its timing without reducing turnover.

On Train+Val, Monday and Friday each cut direct rotations from 50 to 23
and improved net at all six venue and cost combinations. Wednesday cut
rotations to 26 but improved net only at 3× on Coinbase. The two venues
share the ETF history. These results cannot establish that a calendar
rule reliably improves returns across regimes.

## Comparison with the five-session hold

At 2× costs, [Batch 39](batch39-etf-hysteresis.md) kept 32 Train+Val
rotations. Friday saved about $10.11 per venue versus daily, compared
with about $6.52 for the five-session hold. Both lost ground in 2022.
The table gives whole-account net changes versus daily in percentage
points. The hold is a prior result and is excluded from the four-rule
screen.

| Rule | 2022 | Coinbase | Alpaca |
|---|---:|---:|---:|
| Batch 39 `min_hold_5d` | −6.43 | +3.82 | +1.84 |
| `mon_weekly` | −6.43 | +5.36 | +3.05 |
| `wed_weekly` | −2.29 | −1.09 | −1.91 |
| `fri_weekly` | −3.83 | +8.07 | +5.52 |

## Why Batch 39 lost 6.43 points in 2022

**The switch from SMH to XLE moved from January 4 to January 10.**
Selling SMH at $142.35 instead of $154.03 cost 3.458266 points.
Buying XLE at $25.91 instead of $24.40 cost another 2.734489 points.
Both accounts sold XLE on January 24 at $25.73. The hold then had
less than $225 available for lots 3 and 4, costing another 0.241016
points. Both could fund the full cap again by lot 5.

Each path made 17 switches and one rotation. The hold saved $0.103738
in fees but earned $32.168856 less after fees, taking the $500 return
from 6.989201% to 0.555430%. Each row pairs a closed lot at 2× costs.
Prices are exact adjusted opens in USD. “Same” means identical dates
and prices. P&L includes both sides' fees. Δ is hold minus daily.

| Lot | `baseline_1d` | `min_hold_5d` | Daily P&L $ | Hold P&L $ | Δ net pp |
|---:|---|---|---:|---:|---:|
| 1 | SMH 2022-01-03 @ 151.68 → 2022-01-04 @ 154.03 | SMH 2022-01-03 @ 151.68 → 2022-01-10 @ 142.35 | 3.029442 | -14.261890 | -3.458266 |
| 2 | XLE 2022-01-04 @ 24.4 → 2022-01-24 @ 25.73 | XLE 2022-01-10 @ 25.91 → 2022-01-24 @ 25.73 | 11.790290 | -1.882154 | -2.734489 |
| 3 | XLE 2022-01-25 @ 26.43 → 2022-01-26 @ 27.85 | Same | 11.614832 | 10.781453 | -0.166676 |
| 4 | XLE 2022-01-31 @ 27.57 → 2022-02-14 @ 29.54 | Same | 15.595585 | 15.223884 | -0.074340 |
| 5 | XLE 2022-02-16 @ 29.02 → 2022-02-18 @ 28.55 | Same | -4.086308 | -4.086308 | 0.000000 |
| 6 | XLE 2022-03-21 @ 31.81 → 2022-04-12 @ 33.48 | Same | 11.339172 | 11.339172 | 0.000000 |
| 7 | XLE 2022-08-17 @ 32.99 → 2022-08-18 @ 33.69 | Same | 4.315085 | 4.315085 | 0.000000 |
| 8 | XLE 2022-12-01 @ 40.01 → 2022-12-06 @ 37.88 | Same | -12.403873 | -12.403873 | 0.000000 |
| 9 | XLE 2022-12-14 @ 37.95 → 2022-12-15 @ 36.97 | Same | -6.248218 | -6.248218 | 0.000000 |

## All 36 runs

The 2022 ETF-only account resets separately from Train+Val on each
venue (2023-03-05 through 2025-09-10). Only direct ETF rotations wait
for a scheduled session. Switches include cash transitions. ETF fees
include resizes. Net, maximum drawdown, annualized Calmar and breaker
trips cover the entire account. Parentheses give changes versus daily
within a window, venue and cost tier. Percent changes are in percentage
points. Round each value independently for display. The [exact report](batch41-weekly-cadence.json)
preserves all rational values, deltas and both lot histories. See the
[frozen protocol](../specs/FLEET-813.md) for cash entries, safety exits
and holiday handling.

| Window or venue | Cost | Rule | Switches | Rotations | ETF fees $ | Net % | Max DD % | Calmar | Trips |
|---|---:|---|---:|---:|---:|---:|---:|---:|---:|
| 2022 | 1× | daily_baseline | 17 | 1 | 2.043513 | 7.401397 | 3.281633 | 2.255401 | 0 |
| 2022 | 1× | mon_weekly | 17 (+0) | 1 (+0) | 1.992941 (-0.050573) | 0.967390 (-6.434006) | 3.814729 (+0.533097) | 0.253593 (-2.001807) | 0 (+0) |
| 2022 | 1× | wed_weekly | 17 (+0) | 1 (+0) | 2.037664 (-0.005849) | 5.111261 (-2.290136) | 3.350736 (+0.069104) | 1.525414 (-0.729987) | 0 (+0) |
| 2022 | 1× | fri_weekly | 17 (+0) | 1 (+0) | 2.026072 (-0.017441) | 3.574375 (-3.827021) | 3.398766 (+0.117134) | 1.051668 (-1.203732) | 0 (+0) |
| 2022 | 2× | daily_baseline | 17 | 1 | 4.084985 | 6.989201 | 3.369248 | 2.074410 | 0 |
| 2022 | 2× | mon_weekly | 17 (+0) | 1 (+0) | 3.981247 (-0.103738) | 0.555430 (-6.433771) | 3.896690 (+0.527442) | 0.142539 (-1.931871) | 0 (+0) |
| 2022 | 2× | wed_weekly | 17 (+0) | 1 (+0) | 4.072839 (-0.012146) | 4.700633 (-2.288568) | 3.440360 (+0.071112) | 1.366320 (-0.708090) | 0 (+0) |
| 2022 | 2× | fri_weekly | 17 (+0) | 1 (+0) | 4.048771 (-0.036214) | 3.162945 (-3.826256) | 3.489850 (+0.120602) | 0.906327 (-1.168083) | 0 (+0) |
| 2022 | 3× | daily_baseline | 17 | 1 | 6.124418 | 6.577417 | 3.457292 | 1.902477 | 0 |
| 2022 | 3× | mon_weekly | 17 (+0) | 1 (+0) | 5.964935 (-0.159483) | 0.144444 (-6.432973) | 3.978440 (+0.521148) | 0.036307 (-1.866170) | 0 (+0) |
| 2022 | 3× | wed_weekly | 17 (+0) | 1 (+0) | 6.105529 (-0.018889) | 4.290507 (-2.286910) | 3.530428 (+0.073136) | 1.215294 (-0.687183) | 0 (+0) |
| 2022 | 3× | fri_weekly | 17 (+0) | 1 (+0) | 6.068105 (-0.056313) | 2.752205 (-3.825212) | 3.581389 (+0.124097) | 0.768474 (-1.134002) | 0 (+0) |
| Coinbase | 1× | daily_baseline | 54 | 50 | 10.397545 | 99.453572 | 5.192659 | 6.060663 | 0 |
| Coinbase | 1× | mon_weekly | 27 (-27) | 23 (-27) | 5.394860 (-5.002685) | 103.447411 (+3.993838) | 4.849856 (-0.342803) | 6.702884 (+0.642221) | 0 (+0) |
| Coinbase | 1× | wed_weekly | 32 (-22) | 26 (-24) | 6.120427 (-4.277118) | 97.419858 (-2.033714) | 5.405396 (+0.212737) | 5.723549 (-0.337114) | 0 (+0) |
| Coinbase | 1× | fri_weekly | 27 (-27) | 23 (-27) | 5.330286 (-5.067259) | 106.436601 (+6.983028) | 4.616762 (-0.575897) | 7.207693 (+1.147030) | 0 (+0) |
| Coinbase | 2× | daily_baseline | 54 | 50 | 20.763301 | 94.769372 | 5.329511 | 5.673789 | 0 |
| Coinbase | 2× | mon_weekly | 27 (-27) | 23 (-27) | 10.782693 (-9.980608) | 100.124784 (+5.355411) | 5.051606 (-0.277905) | 6.264566 (+0.590776) | 0 (+0) |
| Coinbase | 2× | wed_weekly | 32 (-22) | 26 (-24) | 12.222904 (-8.540397) | 93.675926 (-1.093446) | 5.509065 (+0.179555) | 5.436178 (-0.237611) | 0 (+0) |
| Coinbase | 2× | fri_weekly | 27 (-27) | 23 (-27) | 10.653436 (-10.109866) | 102.837094 (+8.067722) | 4.810239 (-0.519272) | 6.725310 (+1.051520) | 0 (+0) |
| Coinbase | 3× | daily_baseline | 54 | 50 | 31.103417 | 89.253203 | 5.582465 | 5.152568 | 0 |
| Coinbase | 3× | mon_weekly | 27 (-27) | 23 (-27) | 16.221439 (-14.881978) | 96.599731 (+7.346527) | 5.590040 (+0.007575) | 5.495883 (+0.343316) | 0 (+0) |
| Coinbase | 3× | wed_weekly | 32 (-22) | 26 (-24) | 18.307549 (-12.795867) | 89.943474 (+0.690270) | 5.678880 (+0.096415) | 5.097827 (-0.054741) | 0 (+0) |
| Coinbase | 3× | fri_weekly | 27 (-27) | 23 (-27) | 15.969466 (-15.133950) | 99.235655 (+9.982452) | 5.007288 (-0.575177) | 6.273658 (+1.121090) | 0 (+0) |
| Alpaca | 1× | daily_baseline | 54 | 50 | 10.393284 | 101.201081 | 5.204284 | 6.134610 | 0 |
| Alpaca | 1× | mon_weekly | 27 (-27) | 23 (-27) | 5.311025 (-5.082259) | 102.976260 (+1.775179) | 5.013059 (-0.191225) | 6.460391 (+0.325781) | 0 (+0) |
| Alpaca | 1× | wed_weekly | 32 (-22) | 26 (-24) | 6.039042 (-4.354242) | 98.090403 (-3.110678) | 5.414186 (+0.209902) | 5.746777 (-0.387833) | 0 (+0) |
| Alpaca | 1× | fri_weekly | 27 (-27) | 23 (-27) | 5.323692 (-5.069592) | 105.671714 (+4.470633) | 4.781251 (-0.423034) | 6.918750 (+0.784140) | 0 (+0) |
| Alpaca | 2× | daily_baseline | 54 | 50 | 20.761362 | 96.535392 | 5.384500 | 5.702526 | 0 |
| Alpaca | 2× | mon_weekly | 27 (-27) | 23 (-27) | 10.617979 (-10.143382) | 99.583120 (+3.047727) | 5.233589 (-0.150911) | 6.019730 (+0.317204) | 0 (+0) |
| Alpaca | 2× | wed_weekly | 32 (-22) | 26 (-24) | 12.061648 (-8.699713) | 94.629906 (-1.905486) | 5.583313 (+0.198813) | 5.409253 (-0.293273) | 0 (+0) |
| Alpaca | 2× | fri_weekly | 27 (-27) | 23 (-27) | 10.640266 (-10.121096) | 102.053554 (+5.518162) | 4.993452 (-0.391048) | 6.437930 (+0.735404) | 0 (+0) |
| Alpaca | 3× | daily_baseline | 54 | 50 | 31.100510 | 92.089719 | 5.694804 | 5.184627 | 0 |
| Alpaca | 3× | mon_weekly | 27 (-27) | 23 (-27) | 16.199804 (-14.900706) | 96.035122 (+3.945403) | 5.598535 (-0.096269) | 5.460945 (+0.276318) | 0 (+0) |
| Alpaca | 3× | wed_weekly | 32 (-22) | 26 (-24) | 18.066939 (-13.033570) | 90.629086 (-1.460633) | 5.844861 (+0.150057) | 4.984586 (-0.200041) | 0 (+0) |
| Alpaca | 3× | fri_weekly | 27 (-27) | 23 (-27) | 15.949739 (-15.150770) | 98.431967 (+6.342248) | 5.210530 (-0.484274) | 5.988579 (+0.803952) | 0 (+0) |
