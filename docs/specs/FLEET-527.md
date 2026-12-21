---
ticket: FLEET-527
scope: retrospective offline daily robustness
activation: false
---

# Protocol frozen before replay

Use the exact #337 page and first reproduce #340's entire leaderboard
by SHA-256, including #337 controls. Require exact agreement to all 12
reported places for combined net return and maximum drawdown for every
available center and hold before sweeping. No alternate cache, fitting,
selection, qualification or promotion. Center outcomes already public.

On each asset use Cartesian products excluding the middle pair.

- SMA20/100 level comparison, fast 16/20/24 × slow 80/100/120.
- EMA6/95 crossover, fast 5/6/7 × slow 85/95/105.
- SMA7/21 crossover, fast 6/7/8 × slow 18/21/24.
- BRK150 strict close above N prior closes, N = 130/140/150/160/170,
  excluding 150. Extend the historical prefix for longer breakouts only.

Use #519 accounting and D−2 lag throughout, #523 crossover state and
152-day prefix. BTC transfers only at the cited centers. ETH crossovers
are hypothetical adaptations. Use five calendar folds 2022 through
2026-12-20 inclusive, compounding after flat $10,000 resets and scheduled
liquidations. Compare each center separately at 0, −7, −30, −90 and −180
calendar days applied to **both** endpoints of every fold, preserving
lengths and daily decisions. Recompute warm-up and hold for each shifted
asset and cost. Report shifted center dispersion and paired excess vs
hold. These overlapping histories are neither independent nor prospective.

At each of 5 and 10 bp adverse slippage with 25 bp taker per side,
count strict wins against matched hold using exact combined wealth.
Classify per asset and rule. ROBUST_PLATEAU requires zero-offset center
wins, ≥75% unshifted neighbor wins and ≥4/5 offset wins at **both**
costs. FRAGILE_SPIKE if either cost has ≤25% neighbor wins or ≤1/5
offset wins (including broadly weak rules). MIXED otherwise. Report
neighbor median, extremes and worst peak-to-close drawdown across the
compounded path. No individual grid winner.
