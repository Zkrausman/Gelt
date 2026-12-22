---
ticket: FLEET-634
base: 228c57011fd35ad568a728c6b594634c3221b040
scope: offline retrospective research
activation: false
---

# Frozen real-history protocol

Freeze before scoring. All ranges are UTC, end exclusive. Use the merged
Batch 3 Coinbase catalog
`84d6fa5c36614e1998e87ae9d4e3116ad6a889d543f67a90ecc17c321ece4761`
and only the original Alpaca catalog
`28ac3f3623ed141dd5f89a3ab3c1389f26679d32c78d113cdc08955eb816b5d7`
for venue comparisons. No interpolation or replacement.

- Batch 4 uses the final 517 whole days of joint hourly data. Warm up
  from 2024-05-26 and score [2024-10-25, 2025-10-25). Use actual hourly
  OHLC and aggregate complete UTC days as in the frozen four-column
  design. The scored interval shares 341 days with Batch 3 validation
  and none with its holdout. Preserve the overlay hypothesis, AB,
  timing, rules, gates and mark-to-market accounting. Also calculate
  DSR and Bonferroni across the four trials separately at each stress.
  Require DSR >=0.95 and adjusted p <=0.05 for the overlay at all costs.
- Batch 5 uses the final 320 complete daily bars per asset, entirely
  inside the previously evaluated Batch 3 holdout. Compare 160 days
  from 2026-02-05 with [2026-07-15, 2026-12-22). Monitor each asset
  independently against cash. Each segment buys at the first open,
  marks close to close and exits at the final close. Use the existing
  replay detector. Model a constant per-side cost proxy, with no claim
  of observed slippage. No planted shocks or strategy selection.
- One-way all-in assumptions are 25 bp fee plus 5 bp BTC/ETH or
  30 bp SOL/AVAX/LTC/LINK allowance. Multiply the entire 30/55 bp
  charge by 1, 2 and 3 on every buy and sell, including AB.
- For every asset compare identical UTC closes and adjacent one-step
  returns on the full input windows (Batch 4 hourly and daily, Batch 5
  daily). Require complete matched coverage, return correlation >=0.95
  and median absolute close difference <= the base cost in bp relative
  to Alpaca. Missing, flat or discordant evidence blocks acceptance.
- These are retrospective diagnostics. Prior exposure precludes fresh
  holdout credit. No fallback or tuning. A detector verdict alone
  cannot qualify a strategy. No activation or orders.
