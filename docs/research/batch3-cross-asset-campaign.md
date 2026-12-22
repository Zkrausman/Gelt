# Batch 3 | Six-coin v4 campaign

**UNSCORED** · 60 preregistered trials · 0 scored

Registration [frozen matrix](../../research/campaigns/batch3_preregistration.json) at `77ce8931cfbe803756950f862abba898d36b718d`. SHA-256 `cab650f5caf27d0924918a31f258fdcd4899d1c66c430df5a7b52fa90f21d885`.

## Daily history

| Coin | Coverage | Bars | First | Last |
|---|---|---:|---|---|
| BTC/USD | MISSING | — | — | — |
| ETH/USD | MISSING | — | — | — |
| SOL/USD | MISSING | — | — | — |
| AVAX/USD | MISSING | — | — | — |
| LTC/USD | MISSING | — | — | — |
| LINK/USD | MISSING | — | — | — |

Reason `MISSING_OR_UNVERIFIED_HISTORY`. No valid joint result. Missing series refer to the supplied local lake. No provider requests, interpolation, synthetic replacement or proxy scores. Dashes mean unavailable. No inference about strategy quality follows.

## Registered design

The 60 trials are ten rules per coin. The three adverse slippage tiers are mandatory sensitivities at 5/10/15 bp with 25 bp taker fees per side. The v4 oracle uses D−2 information, open execution, daily low for a triggered stop and terminal liquidation. The eight-vote blend follows the Putri and Sanjaya mapping. RV20 targets 40% annual volatility with exposure capped at one. Cash earns zero unless separately pinned prior-day annual decimal yields are supplied.

Each daily series must end (exclusive) at the UTC midnight opening the fetch date. A verified but lagging series is STALE. Complete archived snapshots remain eligible regardless of their age at replay.

Common completed UTC daily overlap [latest start, earliest end), T days. lake.split: first floor(3T/5) warmup, validation until floor(4T/5), untouched final 20% [floor(4T/5), T). Require >=254 warmup and >=160 days each validation and holdout. Freeze selection before one holdout pass over all 60. No tuning or fallback selection.

Validation only. At every cost count positive full-period results for same rule on five other coins, and positive compounded returns across five contiguous equal-count validation blocks cut at floor(j*N/5). FRAGILE_SPIKE if <=1 peer or <=1 block positive at any cost. ROBUST_PLATEAU if >=4 peers and >=4 blocks positive plus positive own net at every cost. Otherwise MIXED. Select every ROBUST_PLATEAU, no ranking.

50/50 AB initial independent sleeves BTC sma20_100 and ETH brk150 with $5000 each, no transfers. Daily close simple returns. Pearson correlation matrix across 60 trials and AB at 5 bp. Marginal impact = static 90% AB + 10% trial minus AB, annualized sample Sharpe (sqrt(365), zero hurdle) and max daily close drawdown including starting NAV.

Require selection, positive holdout net at all costs, >=15 executed sides at 5 bp, v4_gate DSR >=0.95 and Bonferroni p <=0.05 (5 bp daily Sharpe hurdle across all 60 holdout columns including undefined trials), absolute Pearson correlation with AB <0.50, positive marginal Sharpe and nonpositive marginal DD. Undefined required statistics block qualification. Only qualified non-BTC/ETH symbols may request expansion. No Go or trading changes.

All returns and drawdowns are fractions. Smaller drawdown is better. Selection uses validation only. DSR and Bonferroni cover the full 60 including unselected rules. These diagnostics do not correct for earlier campaigns or serial dependence. The [JSON report](batch3-cross-asset-campaign.json) contains full precision, coverage and the 61×61 matrix when scored. A flat series has undefined correlation.

## Full matrix

| Trial | Validation | Selected | Net 1× | Net 2× | Net 3× | DSR | Adj p | Corr AB | Δ Sharpe | Δ DD | Status |
|---|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---|
| BTC/USD:sma20_100 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| BTC/USD:ema6_95 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| BTC/USD:brk150 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| BTC/USD:donchian55_20 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| BTC/USD:rsi14 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| BTC/USD:rsi14_stop35 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| BTC/USD:log100 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| BTC/USD:log150 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| BTC/USD:blend8 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| BTC/USD:blend8_rv20 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| ETH/USD:sma20_100 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| ETH/USD:ema6_95 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| ETH/USD:brk150 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| ETH/USD:donchian55_20 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| ETH/USD:rsi14 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| ETH/USD:rsi14_stop35 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| ETH/USD:log100 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| ETH/USD:log150 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| ETH/USD:blend8 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| ETH/USD:blend8_rv20 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| SOL/USD:sma20_100 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| SOL/USD:ema6_95 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| SOL/USD:brk150 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| SOL/USD:donchian55_20 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| SOL/USD:rsi14 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| SOL/USD:rsi14_stop35 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| SOL/USD:log100 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| SOL/USD:log150 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| SOL/USD:blend8 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| SOL/USD:blend8_rv20 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| AVAX/USD:sma20_100 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| AVAX/USD:ema6_95 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| AVAX/USD:brk150 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| AVAX/USD:donchian55_20 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| AVAX/USD:rsi14 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| AVAX/USD:rsi14_stop35 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| AVAX/USD:log100 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| AVAX/USD:log150 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| AVAX/USD:blend8 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| AVAX/USD:blend8_rv20 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| LTC/USD:sma20_100 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| LTC/USD:ema6_95 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| LTC/USD:brk150 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| LTC/USD:donchian55_20 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| LTC/USD:rsi14 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| LTC/USD:rsi14_stop35 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| LTC/USD:log100 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| LTC/USD:log150 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| LTC/USD:blend8 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| LTC/USD:blend8_rv20 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| LINK/USD:sma20_100 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| LINK/USD:ema6_95 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| LINK/USD:brk150 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| LINK/USD:donchian55_20 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| LINK/USD:rsi14 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| LINK/USD:rsi14_stop35 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| LINK/USD:log100 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| LINK/USD:log150 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| LINK/USD:blend8 | — | — | — | — | — | — | — | — | — | — | UNSCORED |
| LINK/USD:blend8_rv20 | — | — | — | — | — | — | — | — | — | — | UNSCORED |

## Go Allowlist Expansion Request

None. No eligible non-BTC/ETH result.

## Offline use

Run from the trusted checkout root with a fresh output directory. Use `python3 -m research.campaigns.batch3_cross_asset --lake DIR --manifest-sha256 HEX --confirm-untouched --out-dir OUT` only for a separately verified historical snapshot. The manifest pin covers the canonical lake payload. Optional `--rates CSV --rates-sha256 HEX` pins exact CSV bytes. The caller must establish origin and prior holdout isolation. Checksums cannot establish either. Preserve the reservation and reports. A fresh directory cannot prevent a deliberate rerun elsewhere. No Go allowlist edits, live activation or trading authority.
