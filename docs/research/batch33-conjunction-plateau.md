# Batch 33 · How sensitive is the signed-variance and VolCap conjunction?

**NOT_QUALIFIED · ROUTE_SHADOW_ONLY · tier3_locked: true**

**All 26 neighbors passed on both venues at 2× fees. All 26 also
passed the all-tier risk screen.** The worst drawdown across 162 paths
was 9.438543%, on Alpaca at 3× for (28, 90, 15) and (35, 90, 15).
There were no breaker trips, halts or dust.

Net return varied most when two windows changed together. At 2× fees,
moving from 28 to 35 BTC returns alone left net above 101% on both
venues. Shortening the ETF lookback from 120 to 90 alone left both
above 98%. Combining those changes brought both down to about 71%.
All three InvVol settings in that corner produced the six lowest 2×
returns. Only (28, 120, 30) exceeded the center on both venues.
The prespecified center remains **(28, 120, 20)**.

| Venue at 2× | Center net % | Neighbor net range % | Median absolute distance (percentage points) | Above center |
|---|---:|---:|---:|---:|
| Coinbase | 111.501034 | 71.167394–114.429411 | 9.781287 | 1/26 |
| Alpaca | 112.146696 | 71.037502–115.649755 | 10.143611 | 1/26 |

Distance is the absolute difference from center net on the same venue.
The median averages the two middle distances among 26 neighbors.

## Fee stress and annual returns

All 486 annual slices were positive. Each row below summarizes the
same 27 tuples × two venues × three fee tiers, including the center.
The annual extrema can belong to different paths.

| Period | Lowest net % | Median net % | Highest net % | Worst drawdown % |
|---|---:|---:|---:|---:|
| Full | 68.492198 | 101.575264 | 118.409568 | 9.438543 |
| 2023 from March 5 | 12.837038 | 24.827565 | 36.467664 | 9.438543 |
| 2024 | 31.098663 | 38.758077 | 47.884669 | 9.006086 |
| 2025 through September 10 | 3.619280 | 16.093967 | 20.317510 | 8.192627 |

The six center paths below match the registered account at every fee
tier. Each fee tier replays execution and sizing. On Coinbase the 1×
center traded 50 ETF sides and the 2× center traded 51, so the cost
comparison includes a change in trades.

| Venue | Fees | Full net % | Full drawdown % | 2023 net % | 2024 net % | 2025 net % |
|---|---:|---:|---:|---:|---:|---:|
| Coinbase | 1× | 110.784651 | 7.362691 | 33.801466 | 35.303018 | 16.431537 |
| Coinbase | 2× | 111.501034 | 7.734395 | 32.761503 | 37.693061 | 15.698647 |
| Coinbase | 3× | 109.445706 | 7.548759 | 33.159145 | 36.519273 | 15.214329 |
| Alpaca | 1× | 115.665449 | 7.371905 | 33.856148 | 39.150486 | 15.786392 |
| Alpaca | 2× | 112.146696 | 7.772537 | 32.813458 | 38.383514 | 15.427644 |
| Alpaca | 3× | 110.053506 | 7.589196 | 33.187528 | 37.205965 | 14.945874 |

## The 27 tuples at 2× fees

Each venue cell shows net return % / maximum drawdown %. The bold row
is the center. The first three columns give window lengths in sessions.

| BTC | ETF | InvVol | Coinbase | Alpaca |
|---:|---:|---:|---:|---:|
| 21 | 90 | 15 | 94.551104 / 8.277952 | 96.096427 / 8.338838 |
| 21 | 90 | 20 | 96.492170 / 8.273640 | 96.749234 / 8.334303 |
| 21 | 90 | 30 | 97.483843 / 8.261171 | 97.742115 / 8.321495 |
| 21 | 120 | 15 | 103.178861 / 6.352526 | 102.548672 / 6.441684 |
| 21 | 120 | 20 | 102.375061 / 6.904322 | 102.231999 / 6.990386 |
| 21 | 120 | 30 | 110.664168 / 6.311144 | 110.607668 / 6.398994 |
| 21 | 150 | 15 | 97.668414 / 8.425198 | 98.088905 / 8.425198 |
| 21 | 150 | 20 | 102.035811 / 8.425198 | 102.111793 / 8.425198 |
| 21 | 150 | 30 | 107.561866 / 8.425198 | 107.810756 / 8.425198 |
| 28 | 90 | 15 | 94.132027 / 9.153278 | 96.073831 / 9.163616 |
| 28 | 90 | 20 | 98.110100 / 9.145736 | 100.003526 / 9.156038 |
| 28 | 90 | 30 | 97.917680 / 9.128340 | 99.748055 / 9.138589 |
| 28 | 120 | 15 | 111.449892 / 7.178558 | 111.453900 / 7.219344 |
| **28** | **120** | **20** | **111.501034 / 7.734395** | **112.146696 / 7.772537** |
| 28 | 120 | 30 | 114.429411 / 7.124950 | 115.649755 / 7.165147 |
| 28 | 150 | 15 | 101.519549 / 8.425198 | 103.260574 / 8.425198 |
| 28 | 150 | 20 | 105.058202 / 8.425198 | 106.599067 / 8.425198 |
| 28 | 150 | 30 | 108.474207 / 8.425198 | 110.103587 / 8.425198 |
| 35 | 90 | 15 | 72.080625 / 9.153278 | 71.961110 / 9.163616 |
| 35 | 90 | 20 | 71.167394 / 9.145736 | 71.037502 / 9.156038 |
| 35 | 90 | 30 | 71.352147 / 9.128340 | 71.246916 / 9.138589 |
| 35 | 120 | 15 | 102.861055 / 7.178558 | 102.531120 / 7.219344 |
| 35 | 120 | 20 | 101.885915 / 7.734395 | 101.894376 / 7.772537 |
| 35 | 120 | 30 | 103.812572 / 7.124950 | 103.772412 / 7.165147 |
| 35 | 150 | 15 | 99.287951 / 8.425198 | 99.301552 / 8.425198 |
| 35 | 150 | 20 | 101.553579 / 8.425198 | 101.569465 / 8.425198 |
| 35 | 150 | 30 | 103.947820 / 8.425198 | 103.937171 / 8.425198 |

## What stayed fixed

The [Batch 32 manifest](../../cmd/gelt-qualify/testdata/manifests/barbell500-120d-signedvar-volcap-invvol.json)
defines the center of the grid. Every account started with $225 in each
sleeve and $50 in reserve. Base fees per side were 5 basis points for
ETFs and 25 for crypto. Multipliers of 1×, 2× and 3× applied to both.

- Every five ETF sessions on the schedule anchored in 2021, buy the
  strongest positive prior-close gain over 90, 120 or 150 sessions among
  GLD, QQQ, SMH, TLT and XLE. Break ties alphabetically.
- At the next crypto open, require positive total squared BTC returns
  over the last 21, 28 or 35 completed days. Squared gains must sum to at
  least the sum of squared losses. Closing the gate exits either asset.
  With the gate open, choose the stronger BTC or ETH breakout above
  the prior 55 closes and exit below the prior 20 closes. VolCap vetoes
  entry if the winner’s trailing 20-day population standard deviation
  of daily simple returns reaches 4%. There is no substitute trade.
- Size by inverse volatility using 15, 20 or 30 prior daily returns of
  the equal-budget control with both signals active. Include cash days
  and limit sleeve budgets to $150–$300.

The 2× screen requires positive net return, drawdown strictly below 15%,
no breaker trips, no halt and no dust **on both venues**. The all-tier
screen retains the 2× net condition and applies the risk checks at all
three fees. Both rates exclude the center. A simultaneous $425 floor
and 15% peak drawdown breach counts as one trip. Positions, equity and
breaker state carry across years. Only the local drawdown high resets.

## Evidence and limits

The compiled Go replay used only `trainval-macro-etf-6-1d`,
`trainval-coinbase-1d-pre20250911` and `trainval-alpaca-1d-pre20250911`.
The ETF history begins July 27, 2020 for warm-up. The account covers
March 5, 2023 through September 10, 2025 UTC. The three slices have
302, 366 and 253 daily marks. Only 2024 covers a full year.

The [exact record](batch33-conjunction-plateau.json) includes the input
hashes and all 162 paths. Each path stores net return and maximum
drawdown as exact fractions of one, plus distinct trip counts for the
full period and each year. Display percentages round once to six places,
ties to even. Both compiled center reports matched their
[Batch 32 hashes](batch32-signedvar-plateau-and-conjunction.json).
See [FLEET-773](../specs/FLEET-773.md) for the commands and checks.

The grid reuses the same Train+Val observations. Its overlapping windows
provide no independent forward evidence. The sealed period remained
untouched. No setting was selected and no routing decision changed.
