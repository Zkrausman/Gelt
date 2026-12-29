# Batch 44 · Crypto volatility sizing and ETH relative strength

**NOT_QUALIFIED · ROUTE_SHADOW_ONLY · tier3_locked: true**

Train+Val, 2023-03-05 through 2025-09-10 UTC. Four preregistered rules per venue and fee tier. Each account starts with $500, including $50 in reserve. The ETF plan stays fixed. Base costs per side are 5 bp for ETFs and 25 bp for crypto.

Against the matched control, both net return and maximum drawdown improved in 0/6 comparisons for RV sizing, 0/6 for the ETH gate and 0/6 for the joint rule. Breaker trips across all 24 accounts totaled 0. Ties are excluded.

Positive net deltas and negative drawdown deltas favor the alternative. High days count continuing positions above 80% annualized RV in the sizing rules. Trims target $150 gross. Restorations toward $225 retain the $150 minimum buy. The relative gate vetoes a new ETH winner unless ETH/BTC rose over 20 completed days.

| Venue | Cost | Rule | Net % | Δ net pp | Max DD % | Δ DD pp | ETF fees $ | Crypto fees $ | Δ crypto fees $ | Exits | High days | Trims / adds | Blocked trims / adds | ETH vetoes | Breakers |
|---|---:|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| coinbase | 1× | control_fixed_225 | 101.839140056292 | 0.000000000000 | 7.490533499362 | 0.000000000000 | 11.706169477457 | 12.129712579311 | 0.000000000000 | 10 | 0 | 0 / 0 | 0 / 0 | 0 | 0 |
| coinbase | 1× | crypto_rv20_half_scale | 102.198775663104 | 0.359635606812 | 7.490533499362 | 0.000000000000 | 11.706169477457 | 12.134219291176 | 0.004506711865 | 10 | 6 | 1 / 0 | 1 / 2 | 0 | 0 |
| coinbase | 1× | crypto_eth_btc_ratio_gate | 101.839140056292 | 0.000000000000 | 7.490533499362 | 0.000000000000 | 11.706169477457 | 12.129712579311 | 0.000000000000 | 10 | 0 | 0 / 0 | 0 / 0 | 0 | 0 |
| coinbase | 1× | crypto_vol_and_ratio_joint | 102.198775663104 | 0.359635606812 | 7.490533499362 | 0.000000000000 | 11.706169477457 | 12.134219291176 | 0.004506711865 | 10 | 6 | 1 / 0 | 1 / 2 | 0 | 0 |
| coinbase | 2× | control_fixed_225 | 96.732925662230 | 0.000000000000 | 7.574854178337 | 0.000000000000 | 23.363286846829 | 24.185238427604 | 0.000000000000 | 10 | 0 | 0 / 0 | 0 / 0 | 0 | 0 |
| coinbase | 2× | crypto_rv20_half_scale | 97.089993608246 | 0.357067946015 | 7.574854178337 | 0.000000000000 | 23.363286846829 | 24.194209984036 | 0.008971556433 | 10 | 6 | 1 / 0 | 1 / 2 | 0 | 0 |
| coinbase | 2× | crypto_eth_btc_ratio_gate | 96.732925662230 | 0.000000000000 | 7.574854178337 | 0.000000000000 | 23.363286846829 | 24.185238427604 | 0.000000000000 | 10 | 0 | 0 / 0 | 0 / 0 | 0 | 0 |
| coinbase | 2× | crypto_vol_and_ratio_joint | 97.089993608246 | 0.357067946015 | 7.574854178337 | 0.000000000000 | 23.363286846829 | 24.194209984036 | 0.008971556433 | 10 | 6 | 1 / 0 | 1 / 2 | 0 | 0 |
| coinbase | 3× | control_fixed_225 | 91.635683887658 | 0.000000000000 | 7.661623482408 | 0.000000000000 | 34.952364497121 | 36.167232574339 | 0.000000000000 | 10 | 0 | 0 / 0 | 0 / 0 | 0 | 0 |
| coinbase | 3× | crypto_rv20_half_scale | 91.990200795129 | 0.354516907471 | 7.661623482408 | 0.000000000000 | 34.952364497121 | 36.180627419709 | 0.013394845370 | 10 | 6 | 1 / 0 | 1 / 2 | 0 | 0 |
| coinbase | 3× | crypto_eth_btc_ratio_gate | 91.635683887658 | 0.000000000000 | 7.661623482408 | 0.000000000000 | 34.952364497121 | 36.167232574339 | 0.000000000000 | 10 | 0 | 0 / 0 | 0 / 0 | 0 | 0 |
| coinbase | 3× | crypto_vol_and_ratio_joint | 91.990200795129 | 0.354516907471 | 7.661623482408 | 0.000000000000 | 34.952364497121 | 36.180627419709 | 0.013394845370 | 10 | 6 | 1 / 0 | 1 / 2 | 0 | 0 |
| alpaca | 1× | control_fixed_225 | 109.456319559834 | 0.000000000000 | 7.490615201717 | 0.000000000000 | 11.706169477457 | 11.100513507637 | 0.000000000000 | 9 | 0 | 0 / 0 | 0 / 0 | 0 | 0 |
| alpaca | 1× | crypto_rv20_half_scale | 108.078076573305 | -1.378242986529 | 7.490615201717 | 0.000000000000 | 11.706169477457 | 11.083242292267 | -0.017271215370 | 9 | 5 | 1 / 0 | 0 / 1 | 0 | 0 |
| alpaca | 1× | crypto_eth_btc_ratio_gate | 109.456319559834 | 0.000000000000 | 7.490615201717 | 0.000000000000 | 11.706169477457 | 11.100513507637 | 0.000000000000 | 9 | 0 | 0 / 0 | 0 / 0 | 0 | 0 |
| alpaca | 1× | crypto_vol_and_ratio_joint | 108.078076573305 | -1.378242986529 | 7.490615201717 | 0.000000000000 | 11.706169477457 | 11.083242292267 | -0.017271215370 | 9 | 5 | 1 / 0 | 0 / 1 | 0 | 0 |
| alpaca | 2× | control_fixed_225 | 104.536591554705 | 0.000000000000 | 7.574959384700 | 0.000000000000 | 23.363286846829 | 22.131959824516 | 0.000000000000 | 9 | 0 | 0 / 0 | 0 / 0 | 0 | 0 |
| alpaca | 2× | crypto_rv20_half_scale | 103.168188680062 | -1.368402874643 | 7.574959384700 | 0.000000000000 | 23.363286846829 | 22.097577842741 | -0.034381981775 | 9 | 5 | 1 / 0 | 0 / 1 | 0 | 0 |
| alpaca | 2× | crypto_eth_btc_ratio_gate | 104.536591554705 | 0.000000000000 | 7.574959384700 | 0.000000000000 | 23.363286846829 | 22.131959824516 | 0.000000000000 | 9 | 0 | 0 / 0 | 0 / 0 | 0 | 0 |
| alpaca | 2× | crypto_vol_and_ratio_joint | 103.168188680062 | -1.368402874643 | 7.574959384700 | 0.000000000000 | 23.363286846829 | 22.097577842741 | -0.034381981775 | 9 | 5 | 1 / 0 | 0 / 1 | 0 | 0 |
| alpaca | 3× | control_fixed_225 | 99.624910319264 | 0.000000000000 | 7.661753426315 | 0.000000000000 | 34.952364497121 | 33.094955875713 | 0.000000000000 | 9 | 0 | 0 / 0 | 0 / 0 | 0 | 0 |
| alpaca | 3× | crypto_rv20_half_scale | 98.266283854684 | -1.358626464580 | 7.661753426315 | 0.000000000000 | 34.952364497121 | 33.043622382089 | -0.051333493624 | 9 | 5 | 1 / 0 | 0 / 1 | 0 | 0 |
| alpaca | 3× | crypto_eth_btc_ratio_gate | 99.624910319264 | 0.000000000000 | 7.661753426315 | 0.000000000000 | 34.952364497121 | 33.094955875713 | 0.000000000000 | 9 | 0 | 0 / 0 | 0 / 0 | 0 | 0 |
| alpaca | 3× | crypto_vol_and_ratio_joint | 98.266283854684 | -1.358626464580 | 7.661753426315 | 0.000000000000 | 34.952364497121 | 33.043622382089 | -0.051333493624 | 9 | 5 | 1 / 0 | 0 / 1 | 0 | 0 |

The venues share the ETF history and fee tiers repeat the same dates. These descriptive comparisons confer no selection or qualification. See the [frozen protocol](../specs/FLEET-826.md) and [exact receipt](batch44-crypto-sizing.json).
