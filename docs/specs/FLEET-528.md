---
ticket: FLEET-528
scope: isolated offline research
activation: false
---

# Frozen portfolio protocol

Before scoring, fix #337 annual resets ($10,000, 2022 through 2026-12-20,
152 preceding bars), D−2 decisions, D open fills and final close liquidation.
A = BTC SMA20/100, B = ETH close BRK150, C = BTC close BRK150 (MIXED).
Run A, B, C, equal BTC/ETH hold, halves AB, thirds ABC, and thirds ABC with
#342 realized_vol_sizing per sleeve (20 simple returns, 40% annual target,
zero at zero volatility, refuse insufficient history). No fitting.
Equal initial dollars each year, drift thereafter. No transfers, netting,
leverage or recycling idle cash. Daily within-sleeve targets floored to bp.
Use #337 receipt floors, $10 minimum, 25 bp taker and 5/10 bp adverse fills.
Sum executed gross divided by total pretrade NAV per execution event.
Mark cash and residual dust. Chain daily returns across resets. Use #337
statistics and one common #337 BTC 60-day lagged regime for paired comparisons.
Pearson correlations of aligned daily net returns. Compare each blend against
each constituent on strictly lower maximum drawdown and at least equal net
return in the combined period at both costs. Descriptive reuse only.
