# Batch 4 · Historical ensemble

Warmup began 2024-05-26. Scored 365 days from 2024-10-25 through 2025-10-24 UTC. 341 days overlap Batch 3 validation and none overlap its holdout. Daily decisions use complete UTC days aggregated from hourly candles.

| Stress | Book | Net | Sharpe | Max DD | Sides | DSR | Adjusted p |
|---|---|---:|---:|---:|---:|---:|---:|
| 1× | hourly | -43.15% | -1.5821 | 55.78% | 230 | 0.0064 | 1.0000 |
| 1× | ab | 35.93% | 1.4975 | 13.67% | 28 | — | — |
| 1× | rotation | -25.15% | -0.0241 | 61.17% | 50 | 0.1409 | 1.0000 |
| 1× | mix | -34.15% | -0.6057 | 55.73% | 280 | 0.0490 | 1.0000 |
| 1× | overlay | 0.89% | 0.1853 | 27.57% | 308 | 0.1929 | 1.0000 |
| 2× | hourly | -71.58% | -3.4747 | 77.42% | 230 | 0.0000 | 1.0000 |
| 2× | ab | 30.88% | 1.3167 | 14.51% | 28 | — | — |
| 2× | rotation | -33.64% | -0.1843 | 62.93% | 50 | 0.0352 | 1.0000 |
| 2× | mix | -52.61% | -1.1510 | 66.69% | 280 | 0.0026 | 1.0000 |
| 2× | overlay | -10.86% | -0.2004 | 33.05% | 308 | 0.0338 | 1.0000 |
| 3× | hourly | -85.82% | -5.1098 | 88.49% | 230 | 0.0000 | 1.0000 |
| 3× | ab | 26.08% | 1.1403 | 15.33% | 28 | — | — |
| 3× | rotation | -41.20% | -0.3431 | 66.46% | 50 | 0.0037 | 1.0000 |
| 3× | mix | -63.51% | -1.5154 | 73.21% | 280 | 0.0000 | 1.0000 |
| 3× | overlay | -18.72% | -0.4818 | 37.17% | 308 | 0.0024 | 1.0000 |

## Overlay tests

Each row reports family PBO, then SPA and White reality check versus AB. The overlay must also improve Sharpe and drawdown at every cost.

- 1× PBO 0.4142857142857143, family 1.0000 / 1.0000, overlay 1.0000 / 1.0000. Statistical pass False.
- 2× PBO 0.15714285714285714, family 1.0000 / 1.0000, overlay 1.0000 / 1.0000. Statistical pass False.
- 3× PBO 0.05714285714285714, family 1.0000 / 1.0000, overlay 1.0000 / 1.0000. Statistical pass False.

## Venue agreement

Matched UTC closes only. Missing observations break return pairs. Pass requires full coverage, correlation ≥0.95 and median absolute difference within the base cost. A dash means unavailable.

| Series | Matched / expected | Return pairs | Correlation | Median bp | Pass |
|---|---:|---:|---:|---:|---|
| BTC/USD:1Day | 517 / 517 | 516 | 0.99964 | 3.06140 | True |
| ETH/USD:1Day | 517 / 517 | 516 | 0.99984 | 3.69584 | True |
| SOL/USD:1Day | 425 / 517 | 424 | 0.99638 | 4.43796 | False |
| AVAX/USD:1Day | 517 / 517 | 516 | 0.99987 | 4.53883 | True |
| LTC/USD:1Day | 517 / 517 | 516 | 0.99947 | 4.36711 | True |
| LINK/USD:1Day | 517 / 517 | 516 | 0.99974 | 4.77924 | True |
| BTC/USD:1Hour | 12405 / 12408 | 12402 | 0.99350 | 1.75185 | False |
| ETH/USD:1Hour | 12406 / 12408 | 12404 | 0.99771 | 1.87507 | False |
| SOL/USD:1Hour | 10178 / 12408 | 10173 | 0.99247 | 2.12627 | False |
| AVAX/USD:1Hour | 12406 / 12408 | 12404 | 0.99493 | 2.50508 | False |
| LTC/USD:1Hour | 12406 / 12408 | 12404 | 0.99114 | 2.10292 | False |
| LINK/USD:1Hour | 12401 / 12408 | 12396 | 0.98937 | 2.16201 | False |
| BTC/USD:derived-day | 517 / 517 | 516 | 0.99964 | 3.06140 | True |
| ETH/USD:derived-day | 517 / 517 | 516 | 0.99984 | 3.69584 | True |
| SOL/USD:derived-day | 425 / 517 | 424 | 0.99638 | 4.43796 | False |
| AVAX/USD:derived-day | 517 / 517 | 516 | 0.99987 | 4.53883 | True |
| LTC/USD:derived-day | 517 / 517 | 516 | 0.99947 | 4.36711 | True |
| LINK/USD:derived-day | 517 / 517 | 516 | 0.99975 | 4.78308 | True |

Coinbase catalog `84d6fa5c36614e1998e87ae9d4e3116ad6a889d543f67a90ecc17c321ece4761`.
Alpaca catalog `28ac3f3623ed141dd5f89a3ab3c1389f26679d32c78d113cdc08955eb816b5d7`.
One-way model at 1× is 30 bp BTC/ETH and 55 bp elsewhere. Stresses multiply the entire charge. These are assumptions, not observed fills.
Retrospective only. NONE_QUALIFIED. Tier 3 locked.
