# Batch 29 · Does bounded InvVol help 120-session ETF rotation?

**InvVol reduced maximum drawdown in all 12 paired comparisons but
raised net return in only eight.** The improvement depended on the year.
InvVol trailed fixed sizing in every 2023 slice and led in every 2024
slice. In 2025 it led on Coinbase and trailed on Alpaca at all three
fee tiers for both breakouts. Only 2024 covers a full calendar year.

**NOT_QUALIFIED · ROUTE_SHADOW_ONLY · tier3_locked: true**

## Full Train+Val account

VolCap with InvVol ranked first on both venues by 2× net. Its margin
over fixed VolCap on Alpaca was only 0.020771 percentage points, compared
with 4.621257 on Coinbase. At 1×, fixed VolCap led on Alpaca. Sizing and
crypto entry fees both change, so this comparison cannot isolate the
effect of sizing.

Each pair gives net return % / maximum drawdown % on $500 from
2023-03-05 through 2025-09-10 UTC. The last column subtracts fixed
net from InvVol net before rounding. No account hit either breaker,
halted or left dust.

| Crypto | Venue | Fees | Fixed | InvVol | Net difference (pp) |
|---|---|---:|---:|---:|---:|
| VolCap | Coinbase | 1× | 104.519446 / 10.388713 | 105.108263 / 7.362691 | 0.588817 |
| VolCap | Coinbase | 2× | 101.668706 / 10.485604 | 106.289964 / 7.734395 | 4.621257 |
| VolCap | Coinbase | 3× | 98.826770 / 10.583554 | 104.372469 / 7.548759 | 5.545698 |
| VolCap | Alpaca | 1× | 108.713003 / 10.390909 | 104.856670 / 7.371905 | -3.856334 |
| VolCap | Alpaca | 2× | 106.025387 / 10.487828 | 106.046157 / 7.772537 | 0.020771 |
| VolCap | Alpaca | 3× | 103.346087 / 10.585808 | 104.048095 / 7.589196 | 0.702009 |
| Donchian | Coinbase | 1× | 102.878394 / 10.483678 | 106.476243 / 7.362691 | 3.597848 |
| Donchian | Coinbase | 2× | 99.854305 / 10.592434 | 103.375505 / 7.734395 | 3.521200 |
| Donchian | Coinbase | 3× | 96.839536 / 10.702611 | 97.710405 / 7.548759 | 0.870869 |
| Donchian | Alpaca | 1× | 107.043205 / 10.487594 | 106.168753 / 7.371905 | -0.874452 |
| Donchian | Alpaca | 2× | 104.182353 / 10.596408 | 103.132848 / 7.772537 | -1.049505 |
| Donchian | Alpaca | 3× | 101.330335 / 10.706644 | 97.387289 / 7.589196 | -3.943046 |

## Annual consistency at 2× fees

| Crypto | Venue | Sizing | 2023 partial | 2024 | 2025 partial |
|---|---|---|---:|---:|---:|
| VolCap | Coinbase | Fixed | 36.089960 / 8.120812 | 31.431532 / 10.485604 | 12.749041 / 6.935968 |
| VolCap | Coinbase | InvVol | 32.761503 / 7.734395 | 36.770235 / 5.391727 | 13.609420 / 5.538798 |
| VolCap | Alpaca | Fixed | 36.110345 / 8.128184 | 31.379135 / 10.487828 | 15.213456 / 6.793232 |
| VolCap | Alpaca | InvVol | 32.813458 / 7.772537 | 36.760384 / 5.364411 | 13.438930 / 5.668546 |
| Donchian | Coinbase | Fixed | 36.089960 / 8.120812 | 30.098295 / 10.592434 | 12.879692 / 7.001849 |
| Donchian | Coinbase | InvVol | 32.761503 / 7.734395 | 34.576973 / 5.527386 | 13.829735 / 5.561466 |
| Donchian | Alpaca | Fixed | 36.110345 / 8.128184 | 30.025062 / 10.596408 | 15.371888 / 6.857337 |
| Donchian | Alpaca | InvVol | 32.813458 / 7.772537 | 34.578718 / 5.497473 | 13.647971 / 5.694696 |

The three intervals contain 302, 366 and 253 UTC daily marks. Net divides
the final post-cost mark by the previous year's last mark, or $500 for
the first interval, and subtracts one. The local drawdown high begins at
that same opening value. No positions close or reset just because the
year changes. Breaker trips count distinct dates of entry into the $425
floor or 15% drawdown state on the continuous account. A simultaneous
breach counts once. Each enforced halt still flattens at the next opens.

## Rule and costs

Every fifth ETF session on the original 2021 anchor, choose the strongest
strictly positive 120-session gain among GLD, QQQ, SMH, TLT and XLE.
Use only completed adjusted closes and execute at the next open. Keep
cash if none qualify. BTC/ETH uses the 55/20 breakout with or without
the strict 4% trailing 20-return volatility cap.

Both sleeves start at $225 with $50 idle. InvVol bounds each target at
$150–$300 using the prior 20 daily returns of the equal-budget controls.
Only eligible highs allow resizing. ETF entry/exit cost 5/5 bp, crypto
15/25 bp fixed or 25/25 bp InvVol before stress. Costs affect control
marks and later allocations, so returns need not decrease at every tier.

## Evidence and limits

[All 11 routes](barbell500-unified-trainval-leaderboard.md) had positive
net in all 198 year-by-venue-by-tier slices. The [exact records](batch29-120d-invvol-manifest.json)
give net and drawdown as fractional percentage points and trips as counts.
Tables round once to six places, ties to even. [Reproduction notes](../specs/FLEET-756.md)
describe the compiled evaluator and reconciliation. The same historical
dates underlie these comparisons. They provide no independent regime
replications, qualification or authority to trade. No parameter search
or Holdout access was performed.
