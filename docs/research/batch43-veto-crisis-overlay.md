# Batch 43 · Does defensive parking beat cash during SPY vetoes?

**NOT_QUALIFIED · ROUTE_SHADOW_ONLY · tier3_locked: true**

In 2022, parking raised net return in 6 of 9 matched comparisons and reduced maximum drawdown in 0. Across both Train+Val venues, it raised net return in 6 of 18 and reduced drawdown in 6. The account breaker tripped in 0 of 36 runs.

Drawdown correlation fell below 0.35 in 0 of 9 bear comparisons and 0 of 18 Train+Val comparisons. Both venues share one ETF history. Repeated fee tiers and venues provide no independent veto episodes. Cumulative DSR is unknown. Keep the cash control and make no selection.

## Matched $500 accounts

The 2022 stress leaves crypto idle. Train+Val runs from 2023-03-05 through 2025-09-10. Each fixed $225 book pays 5 bp per ETF side or 25 bp per crypto side times the tier. The $50 reserve stays in cash. Only a vetoed equity winner permits parking. The momentum rule requires a positive 60-session return.

Δ columns measure percentage points versus cash. G/U counts veto opens holding GLD/UUP. Switches count changes directly between ETFs. Buy and sell fees include all ETF trades. ρ compares drawdown depths on days below the cash control peak. DSR uses four local trials. A dash means unavailable. See the [protocol](../specs/FLEET-820.md) and [exact results](batch43-veto-crisis-overlay.json).

| Window | Cost | Rule | Vetoes | G/U | Net % | Δ net | DD % | Δ DD | Switches | Buy $ | Sell $ | ρ | DSR | Trips |
|---|---:|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| 2022 | 1× | control_cash_0pct | 195 | 0/0 | 7.401397 | 0.000000 | 3.281633 | 0.000000 | 1 | 1.0120 | 1.0315 | 1.000000000 | 0.584357904 | 0 |
| 2022 | 1× | veto_gld_only | 195 | 195/0 | 2.810038 | -4.591359 | 8.997578 | 5.715945 | 16 | 2.1364 | 2.1456 | 0.443799109 | 0.252063136 | 0 |
| 2022 | 1× | veto_uup_only | 195 | 0/195 | 11.588343 | 4.186946 | 6.339938 | 3.058305 | 16 | 2.1364 | 2.1676 | 0.887912806 | 0.743916662 | 0 |
| 2022 | 1× | veto_gld_uup_mom60 | 195 | 60/134 | 9.506465 | 2.105069 | 4.316723 | 1.035091 | 20 | 2.6987 | 2.7251 | 0.591796295 | 0.589155876 | 0 |
| 2022 | 2× | control_cash_0pct | 195 | 0/0 | 6.989201 | 0.000000 | 3.369248 | 0.000000 | 1 | 2.0230 | 2.0620 | 1.000000000 | 0.556771941 | 0 |
| 2022 | 2× | veto_gld_only | 195 | 195/0 | 1.952656 | -5.036545 | 9.152375 | 5.783127 | 16 | 4.2707 | 4.2891 | 0.471806019 | 0.219815743 | 0 |
| 2022 | 2× | veto_uup_only | 195 | 0/195 | 10.722187 | 3.732986 | 6.557318 | 3.188070 | 16 | 4.2707 | 4.3329 | 0.891787154 | 0.700299960 | 0 |
| 2022 | 2× | veto_gld_uup_mom60 | 195 | 60/134 | 8.417503 | 1.428302 | 4.621250 | 1.252002 | 20 | 5.3946 | 5.4475 | 0.620417502 | 0.532526380 | 0 |
| 2022 | 3× | control_cash_0pct | 195 | 0/0 | 6.577417 | 0.000000 | 3.457292 | 0.000000 | 1 | 3.0330 | 3.0915 | 1.000000000 | 0.529004580 | 0 |
| 2022 | 3× | veto_gld_only | 195 | 195/0 | 1.096130 | -5.481287 | 9.308381 | 5.851090 | 16 | 6.4029 | 6.4304 | 0.497954564 | 0.190063702 | 0 |
| 2022 | 3× | veto_uup_only | 195 | 0/195 | 9.856896 | 3.279479 | 6.785644 | 3.328352 | 16 | 6.4029 | 6.4962 | 0.895295806 | 0.653960856 | 0 |
| 2022 | 3× | veto_gld_uup_mom60 | 195 | 60/134 | 7.329628 | 0.752211 | 4.929575 | 1.472283 | 20 | 8.0879 | 8.1672 | 0.649063877 | 0.475433204 | 0 |
| coinbase | 1× | control_cash_0pct | 5 | 0/0 | 101.839140 | 0.000000 | 7.490533 | 0.000000 | 50 | 5.8117 | 5.8945 | 1.000000000 | 0.983389889 | 0 |
| coinbase | 1× | veto_gld_only | 5 | 5/0 | 101.964353 | 0.125213 | 7.484506 | -0.006028 | 52 | 5.9213 | 6.0046 | 0.999992435 | 0.983535320 | 0 |
| coinbase | 1× | veto_uup_only | 5 | 0/5 | 101.527004 | -0.312136 | 7.505602 | 0.015068 | 52 | 5.9203 | 6.0024 | 0.999969743 | 0.982919706 | 0 |
| coinbase | 1× | veto_gld_uup_mom60 | 5 | 0/5 | 101.527004 | -0.312136 | 7.505602 | 0.015068 | 52 | 5.9203 | 6.0024 | 0.999969743 | 0.982919706 | 0 |
| coinbase | 2× | control_cash_0pct | 5 | 0/0 | 96.732926 | 0.000000 | 7.574854 | 0.000000 | 50 | 11.5990 | 11.7643 | 1.000000000 | 0.975688997 | 0 |
| coinbase | 2× | veto_gld_only | 5 | 5/0 | 96.813187 | 0.080262 | 7.570893 | -0.003962 | 52 | 11.8150 | 11.9812 | 0.999995499 | 0.975798990 | 0 |
| coinbase | 2× | veto_uup_only | 5 | 0/5 | 96.369815 | -0.363111 | 7.592829 | 0.017974 | 52 | 11.8088 | 11.9727 | 0.999964184 | 0.974926899 | 0 |
| coinbase | 2× | veto_gld_uup_mom60 | 5 | 0/5 | 96.369815 | -0.363111 | 7.592829 | 0.017974 | 52 | 11.8088 | 11.9727 | 0.999964184 | 0.974926899 | 0 |
| coinbase | 3× | control_cash_0pct | 5 | 0/0 | 91.635684 | 0.000000 | 7.661623 | 0.000000 | 50 | 17.3526 | 17.5998 | 1.000000000 | 0.965174730 | 0 |
| coinbase | 3× | veto_gld_only | 5 | 5/0 | 91.669868 | 0.034185 | 7.659893 | -0.001731 | 52 | 17.6704 | 17.9188 | 0.999997079 | 0.965197292 | 0 |
| coinbase | 3× | veto_uup_only | 5 | 0/5 | 91.229110 | -0.406574 | 7.682268 | 0.020644 | 52 | 17.6597 | 17.9049 | 0.999959462 | 0.964029476 | 0 |
| coinbase | 3× | veto_gld_uup_mom60 | 5 | 0/5 | 91.229110 | -0.406574 | 7.682268 | 0.020644 | 52 | 17.6597 | 17.9049 | 0.999959462 | 0.964029476 | 0 |
| alpaca | 1× | control_cash_0pct | 5 | 0/0 | 109.456320 | 0.000000 | 7.490615 | 0.000000 | 50 | 5.8117 | 5.8945 | 1.000000000 | 0.990611688 | 0 |
| alpaca | 1× | veto_gld_only | 5 | 5/0 | 109.581533 | 0.125213 | 7.484586 | -0.006030 | 52 | 5.9213 | 6.0046 | 0.999992677 | 0.990696560 | 0 |
| alpaca | 1× | veto_uup_only | 5 | 0/5 | 109.144183 | -0.312136 | 7.505688 | 0.015073 | 52 | 5.9203 | 6.0024 | 0.999970722 | 0.990322198 | 0 |
| alpaca | 1× | veto_gld_uup_mom60 | 5 | 0/5 | 109.144183 | -0.312136 | 7.505688 | 0.015073 | 52 | 5.9203 | 6.0024 | 0.999970722 | 0.990322198 | 0 |
| alpaca | 2× | control_cash_0pct | 5 | 0/0 | 104.536592 | 0.000000 | 7.574959 | 0.000000 | 50 | 11.5990 | 11.7643 | 1.000000000 | 0.986043537 | 0 |
| alpaca | 2× | veto_gld_only | 5 | 5/0 | 104.616853 | 0.080262 | 7.570997 | -0.003963 | 52 | 11.8150 | 11.9812 | 0.999995638 | 0.986105990 | 0 |
| alpaca | 2× | veto_uup_only | 5 | 0/5 | 104.173481 | -0.363111 | 7.592939 | 0.017980 | 52 | 11.8088 | 11.9727 | 0.999965369 | 0.985562228 | 0 |
| alpaca | 2× | veto_gld_uup_mom60 | 5 | 0/5 | 104.173481 | -0.363111 | 7.592939 | 0.017980 | 52 | 11.8088 | 11.9727 | 0.999965369 | 0.985562228 | 0 |
| alpaca | 3× | control_cash_0pct | 5 | 0/0 | 99.624910 | 0.000000 | 7.661753 | 0.000000 | 50 | 17.3526 | 17.5998 | 1.000000000 | 0.979650976 | 0 |
| alpaca | 3× | veto_gld_only | 5 | 5/0 | 99.659095 | 0.034185 | 7.660022 | -0.001731 | 52 | 17.6704 | 17.9188 | 0.999997158 | 0.979655751 | 0 |
| alpaca | 3× | veto_uup_only | 5 | 0/5 | 99.218337 | -0.406574 | 7.682404 | 0.020651 | 52 | 17.6597 | 17.9049 | 0.999960732 | 0.978908151 | 0 |
| alpaca | 3× | veto_gld_uup_mom60 | 5 | 0/5 | 99.218337 | -0.406574 | 7.682404 | 0.020651 | 52 | 17.6597 | 17.9049 | 0.999960732 | 0.978908151 | 0 |
