# Batch 5 · Historical regime and decay monitor

History covers 2026-02-05 through 2026-07-14 UTC. Forward replay covers 2026-07-15 through 2026-12-21 UTC. Both segments were in the Batch 3 holdout. Each buys once at the initial open and exits at the last close. The monitor compares the last 20 days of each 160-day segment. Constant slippage inputs cannot identify spread drift. Alerts describe asset returns relative to cash and do not establish strategy alpha.

| Stress | Asset | History net | Forward net | Δ daily mean (bp) | Last verdict |
|---|---|---:|---:|---:|---|
| 1× | BTC/USD | -11.51% | -31.18% | -159.743686 | HEALTHY |
| 1× | ETH/USD | -12.31% | -21.89% | -125.493345 | HEALTHY |
| 1× | SOL/USD | -16.27% | -26.31% | -169.200392 | HEALTHY |
| 1× | AVAX/USD | -31.69% | -15.54% | -78.927211 | HEALTHY |
| 1× | LTC/USD | -23.63% | -9.21% | -51.81198 | HEALTHY |
| 1× | LINK/USD | -10.65% | -8.83% | -125.90245 | HEALTHY |
| 2× | BTC/USD | -12.04% | -31.59% | -159.632593 | HEALTHY |
| 2× | ETH/USD | -12.84% | -22.36% | -125.342196 | HEALTHY |
| 2× | SOL/USD | -17.19% | -27.12% | -169.025481 | HEALTHY |
| 2× | AVAX/USD | -32.44% | -16.47% | -78.706978 | HEALTHY |
| 2× | LTC/USD | -24.47% | -10.21% | -51.589933 | HEALTHY |
| 2× | LINK/USD | -11.64% | -9.83% | -125.683882 | HEALTHY |
| 3× | BTC/USD | -12.57% | -32.00% | -159.5215 | HEALTHY |
| 3× | ETH/USD | -13.37% | -22.82% | -125.191047 | HEALTHY |
| 3× | SOL/USD | -18.11% | -27.93% | -168.850571 | HEALTHY |
| 3× | AVAX/USD | -33.19% | -17.40% | -78.486745 | HEALTHY |
| 3× | LTC/USD | -25.31% | -11.21% | -51.367885 | HEALTHY |
| 3× | LINK/USD | -12.62% | -10.83% | -125.465314 | HEALTHY |

## Venue agreement

Matched UTC closes only. Missing observations break return pairs. Pass requires full coverage, correlation ≥0.95 and median absolute difference within the base cost. A dash means unavailable.

| Series | Matched / expected | Return pairs | Correlation | Median bp | Pass |
|---|---:|---:|---:|---:|---|
| BTC/USD:1Day | 320 / 320 | 319 | 0.99999 | 0.69394 | True |
| ETH/USD:1Day | 320 / 320 | 319 | 0.99995 | 1.29365 | True |
| SOL/USD:1Day | 320 / 320 | 319 | 0.99987 | 1.85972 | True |
| AVAX/USD:1Day | 320 / 320 | 319 | 0.99948 | 3.96061 | True |
| LTC/USD:1Day | 320 / 320 | 319 | 0.99979 | 2.40101 | True |
| LINK/USD:1Day | 320 / 320 | 319 | 0.99985 | 2.42701 | True |

Coinbase catalog `84d6fa5c36614e1998e87ae9d4e3116ad6a889d543f67a90ecc17c321ece4761`.
Alpaca catalog `28ac3f3623ed141dd5f89a3ab3c1389f26679d32c78d113cdc08955eb816b5d7`.
One-way model at 1× is 30 bp BTC/ETH and 55 bp elsewhere. Stresses multiply the entire charge. These are assumptions, not observed fills.
Retrospective only. NONE_QUALIFIED. Tier 3 locked.
