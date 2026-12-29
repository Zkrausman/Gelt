# Batch 49 · Can crypto turnover controls reduce fees?

**NOT_QUALIFIED · ROUTE_SHADOW_ONLY · tier3_locked: true**

Crypto stress for 2022 is unavailable. The first three rows show the ETF reference with $275 idle. Both crypto histories cover 2023-03-05 through 2025-09-10. Every account starts at $500 with $50 reserved. Base fees are 5 bp per ETF side and 25 bp per spot side.

Switches include cash. Resizes change the size of the held coin. Deferrals count blocked voluntary trades. Risk exits always take priority. Net and drawdown changes use the same venue and costs. Calmar is annualized and undefined at zero drawdown. Only display values are rounded. See the [protocol](../specs/FLEET-851.md) and [exact results](batch49-crypto-deadband.json).

| Window | Cost | Rule | Net % | Δ net pp | DD % | Δ DD pp | Calmar | Spot switches | Resizes | Deferred | Spot fees $ | Δ spot fees $ | Total fees $ | Trips |
|---|---:|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| 2022 ETF | 1× | control_capped_core | 7.401397 | 0.000000 | 3.281633 | 0.000000 | 2.255401 | 0 | 0 | 0 | 0.000000 | 0.000000 | 2.043513 | 0 |
| 2022 ETF | 2× | control_capped_core | 6.989201 | 0.000000 | 3.369248 | 0.000000 | 2.074410 | 0 | 0 | 0 | 0.000000 | 0.000000 | 4.084985 | 0 |
| 2022 ETF | 3× | control_capped_core | 6.577417 | 0.000000 | 3.457292 | 0.000000 | 1.902477 | 0 | 0 | 0 | 0.000000 | 0.000000 | 6.124418 | 0 |
| coinbase | 1× | control_capped_core | 99.453572 | 0.000000 | 5.192659 | 0.000000 | 6.060663 | 16 | 9 | 0 | 12.125077 | 0.000000 | 22.522622 | 0 |
| coinbase | 1× | min_hold_5d | 99.453572 | 0.000000 | 5.192659 | 0.000000 | 6.060663 | 16 | 9 | 0 | 12.125077 | 0.000000 | 22.522622 | 0 |
| coinbase | 1× | min_hold_10d | 102.259874 | 2.806302 | 5.192659 | 0.000000 | 6.201245 | 16 | 8 | 3 | 12.160243 | 0.035167 | 22.557788 | 0 |
| coinbase | 1× | deadband_25pct | 100.731764 | 1.278192 | 5.192659 | 0.000000 | 6.124841 | 16 | 8 | 1 | 12.141094 | 0.016017 | 22.538639 | 0 |
| coinbase | 2× | control_capped_core | 94.769372 | 0.000000 | 5.329511 | 0.000000 | 5.673789 | 16 | 9 | 0 | 24.192048 | 0.000000 | 44.955350 | 0 |
| coinbase | 2× | min_hold_5d | 94.769372 | 0.000000 | 5.329511 | 0.000000 | 5.673789 | 16 | 9 | 0 | 24.192048 | 0.000000 | 44.955350 | 0 |
| coinbase | 2× | min_hold_10d | 97.550586 | 2.781214 | 5.329511 | 0.000000 | 5.811490 | 16 | 8 | 3 | 24.261335 | 0.069286 | 45.031359 | 0 |
| coinbase | 2× | deadband_25pct | 96.026120 | 1.256747 | 5.329511 | 0.000000 | 5.736158 | 16 | 8 | 1 | 24.223625 | 0.031577 | 44.986926 | 0 |
| coinbase | 3× | control_capped_core | 89.253203 | 0.000000 | 5.582465 | 0.000000 | 5.152568 | 16 | 8 | 0 | 36.170060 | 0.000000 | 67.273477 | 0 |
| coinbase | 3× | min_hold_5d | 89.253203 | 0.000000 | 5.582465 | 0.000000 | 5.152568 | 16 | 8 | 0 | 36.170060 | 0.000000 | 67.273477 | 0 |
| coinbase | 3× | min_hold_10d | 91.989332 | 2.736129 | 5.501307 | -0.081158 | 5.362108 | 16 | 7 | 3 | 36.272559 | 0.102499 | 67.386221 | 0 |
| coinbase | 3× | deadband_25pct | 90.492127 | 1.238924 | 5.545422 | -0.037043 | 5.247109 | 16 | 7 | 1 | 36.216871 | 0.046811 | 67.320287 | 0 |
| alpaca | 1× | control_capped_core | 101.201081 | 0.000000 | 5.204284 | 0.000000 | 6.134610 | 16 | 9 | 0 | 12.258310 | 0.000000 | 22.651594 | 0 |
| alpaca | 1× | min_hold_5d | 101.201081 | 0.000000 | 5.204284 | 0.000000 | 6.134610 | 16 | 9 | 0 | 12.258310 | 0.000000 | 22.651594 | 0 |
| alpaca | 1× | min_hold_10d | 103.986758 | 2.785677 | 5.204284 | 0.000000 | 6.273125 | 16 | 8 | 3 | 12.292920 | 0.034610 | 22.689494 | 0 |
| alpaca | 1× | deadband_25pct | 102.445460 | 1.244379 | 5.204284 | 0.000000 | 6.196628 | 16 | 8 | 1 | 12.273904 | 0.015594 | 22.667188 | 0 |
| alpaca | 2× | control_capped_core | 96.535392 | 0.000000 | 5.384500 | 0.000000 | 5.702526 | 16 | 9 | 0 | 24.466105 | 0.000000 | 45.227466 | 0 |
| alpaca | 2× | min_hold_5d | 96.535392 | 0.000000 | 5.384500 | 0.000000 | 5.702526 | 16 | 9 | 0 | 24.466105 | 0.000000 | 45.227466 | 0 |
| alpaca | 2× | min_hold_10d | 99.273190 | 2.737797 | 5.341169 | -0.043331 | 5.883323 | 16 | 8 | 3 | 24.534300 | 0.068195 | 45.302385 | 0 |
| alpaca | 2× | deadband_25pct | 97.759111 | 1.223719 | 5.350257 | -0.034242 | 5.799193 | 16 | 8 | 1 | 24.496851 | 0.030747 | 45.258213 | 0 |
| alpaca | 3× | control_capped_core | 92.089719 | 0.000000 | 5.694804 | 0.000000 | 5.184627 | 16 | 9 | 0 | 36.633480 | 0.000000 | 67.733990 | 0 |
| alpaca | 3× | min_hold_5d | 92.089719 | 0.000000 | 5.694804 | 0.000000 | 5.184627 | 16 | 9 | 0 | 36.633480 | 0.000000 | 67.733990 | 0 |
| alpaca | 3× | min_hold_10d | 94.783605 | 2.693886 | 5.614050 | -0.080754 | 5.386894 | 16 | 8 | 3 | 36.734383 | 0.100903 | 67.845138 | 0 |
| alpaca | 3× | deadband_25pct | 93.296588 | 1.206869 | 5.658340 | -0.036463 | 5.274927 | 16 | 8 | 1 | 36.679080 | 0.045600 | 67.779589 | 0 |

Venue agreement compares directions against control at each cost. Ties agree only with ties. Neither venue is an independent replication.

| Rule | Fewer spot sides | Lower spot fees | Higher net | Tied net | All criteria | Net agreement | DD agreement |
|---|---:|---:|---:|---:|---:|---:|---:|
| min_hold_5d | 0/6 | 0/6 | 0/6 | 6/6 | 0/6 | 3/3 | 3/3 |
| min_hold_10d | 6/6 | 0/6 | 6/6 | 0/6 | 0/6 | 3/3 | 2/3 |
| deadband_25pct | 6/6 | 0/6 | 6/6 | 0/6 | 0/6 | 3/3 | 2/3 |

All six comparisons must show fewer sides, lower spot fees, higher net, no deeper drawdown and no breaker trips. This screen cannot qualify a strategy.
