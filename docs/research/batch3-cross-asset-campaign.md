# Batch 3 | Six-coin v4 campaign

**SCORED** · 60 preregistered trials · 60 scored

Registration [frozen matrix](../../research/campaigns/batch3_preregistration.json) at `77ce8931cfbe803756950f862abba898d36b718d`. SHA-256 `cab650f5caf27d0924918a31f258fdcd4899d1c66c430df5a7b52fa90f21d885`.

## Result and source

**0 of 60 qualified.** Validation classified 38 trials as FRAGILE_SPIKE and
22 as MIXED. None met the preregistered selection rule. The holdout was
scored once across the full matrix. No expansion or activation follows.

The [Coinbase Exchange candles](https://docs.cdp.coinbase.com/api-reference/exchange-api/rest-api/products/get-product-candles)
catalog passed audit and manifest export. Each timeframe retains its longest
gapless six-coin window in whole UTC days. End dates are exclusive.

| History | Start | End | Days | Bars per coin |
|---|---|---|---:|---:|
| Daily campaign | 2021-09-30 | 2026-12-22 | 1,909 | 1,909 |
| Hourly and joint coverage | 2023-03-05 | 2025-10-25 | 965 | 23,160 |

The frozen campaign uses daily bars only. Validation began 2024-11-18 and
the 382-day holdout began 2025-12-05. The hourly window does not cover this
holdout. From 2021-01-01, SOL lacked 167 initial daily bars and AVAX lacked
272. Hourly gaps include March 2023 and October 2025 interruptions. The
[JSON receipt](batch3-cross-asset-campaign.json) records every source gap and
the selected series hashes. No missing bars were filled.

- Coinbase catalog SHA-256 `84d6fa5c36614e1998e87ae9d4e3116ad6a889d543f67a90ecc17c321ece4761`
- Frozen CLI JSON SHA-256 `3555b9d29cdbaea2f3b7c4873f17a7e4ba6a7efd4f9d72bbc859053b6758e267`

The [original Alpaca receipt](https://github.com/Zkrausman/Gelt/blob/32bb0d5f6228533d0bf39b3555d3001329529bbc/docs/research/batch3-cross-asset-campaign.json)
remains UNSCORED with 321 missing AVAX and 418 missing SOL daily bars.
Its manifest SHA-256 is `28ac3f3623ed141dd5f89a3ab3c1389f26679d32c78d113cdc08955eb816b5d7`
and its published JSON SHA-256 is `d098e70bdb2a2dc09fa4dc1a6922d86ad337a58e56323de95e32ab7104c09327`.
Both previous documents are archived under `snapshot.alpaca_631`.

## Daily history

| Coin | Coverage | Bars | First | Last |
|---|---|---:|---|---|
| BTC/USD | PASS | 1909 | 2021-09-30T00:00:00Z | 2026-12-21T00:00:00Z |
| ETH/USD | PASS | 1909 | 2021-09-30T00:00:00Z | 2026-12-21T00:00:00Z |
| SOL/USD | PASS | 1909 | 2021-09-30T00:00:00Z | 2026-12-21T00:00:00Z |
| AVAX/USD | PASS | 1909 | 2021-09-30T00:00:00Z | 2026-12-21T00:00:00Z |
| LTC/USD | PASS | 1909 | 2021-09-30T00:00:00Z | 2026-12-21T00:00:00Z |
| LINK/USD | PASS | 1909 | 2021-09-30T00:00:00Z | 2026-12-21T00:00:00Z |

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
| BTC/USD:sma20_100 | MIXED | False | -0.304101 | -0.305491 | -0.306879 | 5.477e-05 | 1 | 0.957118 | -0.050148 | 0.0177028 | REJECTED |
| BTC/USD:ema6_95 | MIXED | False | -0.0112739 | -0.0152209 | -0.0191522 | 0.0101787 | 1 | 0.797191 | 0.168268 | -0.0073752 | REJECTED |
| BTC/USD:brk150 | FRAGILE_SPIKE | False | -0.026973 | -0.0279455 | -0.0289171 | 2.56318e-14 | 1 | 0.197561 | -0.0267842 | -0.0137393 | REJECTED |
| BTC/USD:donchian55_20 | MIXED | False | -0.160191 | -0.163543 | -0.166882 | 0.000756791 | 1 | 0.478629 | -0.0387818 | -0.00244754 | REJECTED |
| BTC/USD:rsi14 | MIXED | False | -0.404252 | -0.40663 | -0.408999 | 0.000133408 | 1 | 0.0339517 | -0.332624 | 0.0178966 | REJECTED |
| BTC/USD:rsi14_stop35 | MIXED | False | -0.457712 | -0.460416 | -0.463107 | 4.03169e-05 | 1 | 0.0305236 | -0.378298 | 0.0229455 | REJECTED |
| BTC/USD:log100 | MIXED | False | -0.0972358 | -0.0999401 | -0.102636 | 0.00364919 | 1 | 0.813344 | 0.122966 | -0.000145778 | REJECTED |
| BTC/USD:log150 | FRAGILE_SPIKE | False | -0.153476 | -0.156855 | -0.160221 | 0.00144184 | 1 | 0.799551 | 0.0583515 | 0.000334651 | REJECTED |
| BTC/USD:blend8 | MIXED | False | -0.111597 | -0.115978 | -0.120335 | 0.00150932 | 1 | 0.751349 | 0.0389254 | -0.00486111 | REJECTED |
| BTC/USD:blend8_rv20 | MIXED | False | -0.108492 | -0.112881 | -0.117261 | 0.00139684 | 1 | 0.748788 | 0.0335449 | -0.00501334 | REJECTED |
| ETH/USD:sma20_100 | MIXED | False | 0.107503 | 0.10529 | 0.103082 | 0.0244096 | 1 | 0.532627 | 0.31186 | -0.0251183 | REJECTED |
| ETH/USD:ema6_95 | FRAGILE_SPIKE | False | -0.080763 | -0.0862619 | -0.0917279 | 0.00414612 | 1 | 0.543898 | 0.0699951 | -0.0121544 | REJECTED |
| ETH/USD:brk150 | FRAGILE_SPIKE | False | 0.0146316 | 0.0115923 | 0.00856205 | 0.0142708 | 1 | 0.57181 | 0.0610964 | -0.0177985 | REJECTED |
| ETH/USD:donchian55_20 | FRAGILE_SPIKE | False | -0.137839 | -0.139562 | -0.141281 | 0.00197993 | 1 | 0.609014 | 0.0419547 | -0.00248493 | REJECTED |
| ETH/USD:rsi14 | FRAGILE_SPIKE | False | -0.236166 | -0.239216 | -0.242253 | 0.00310195 | 1 | 0.0897259 | -0.0940824 | 0.0213055 | REJECTED |
| ETH/USD:rsi14_stop35 | FRAGILE_SPIKE | False | -0.294559 | -0.298077 | -0.301578 | 0.00188832 | 1 | 0.0849189 | -0.143413 | 0.0263698 | REJECTED |
| ETH/USD:log100 | MIXED | False | -0.0749926 | -0.081445 | -0.0878525 | 0.00747692 | 1 | 0.44286 | 0.121647 | -0.0186341 | REJECTED |
| ETH/USD:log150 | FRAGILE_SPIKE | False | -0.0889728 | -0.0898834 | -0.0907931 | 0.00421633 | 1 | 0.634221 | 0.107867 | -0.00769014 | REJECTED |
| ETH/USD:blend8 | FRAGILE_SPIKE | False | -0.180902 | -0.1848 | -0.188602 | 0.000831037 | 1 | 0.573437 | -0.0205278 | -0.00837759 | REJECTED |
| ETH/USD:blend8_rv20 | FRAGILE_SPIKE | False | -0.162481 | -0.166197 | -0.169908 | 0.000618944 | 1 | 0.581873 | -0.0281461 | -0.00690933 | REJECTED |
| SOL/USD:sma20_100 | FRAGILE_SPIKE | False | -0.212443 | -0.214017 | -0.215587 | 0.00133427 | 1 | 0.682809 | 0.0382701 | 0.00435651 | REJECTED |
| SOL/USD:ema6_95 | FRAGILE_SPIKE | False | 0.0596321 | 0.057515 | 0.055402 | 0.0214479 | 1 | 0.575417 | 0.272157 | -0.0221891 | REJECTED |
| SOL/USD:brk150 | FRAGILE_SPIKE | False | -0.0321968 | -0.0370237 | -0.0418266 | 0.00361358 | 1 | 0.152879 | -0.0173126 | -0.0132296 | REJECTED |
| SOL/USD:donchian55_20 | FRAGILE_SPIKE | False | -0.177733 | -0.179376 | -0.181015 | 0.00222261 | 1 | 0.677542 | 0.073621 | 0.000969915 | REJECTED |
| SOL/USD:rsi14 | FRAGILE_SPIKE | False | -0.445116 | -0.447331 | -0.449537 | 0.000345218 | 1 | 0.121665 | -0.284142 | 0.023011 | REJECTED |
| SOL/USD:rsi14_stop35 | FRAGILE_SPIKE | False | -0.393049 | -0.396076 | -0.399088 | 0.000658966 | 1 | 0.125972 | -0.234997 | 0.0182079 | REJECTED |
| SOL/USD:log100 | FRAGILE_SPIKE | False | -0.0125267 | -0.0164687 | -0.020395 | 0.0119636 | 1 | 0.593592 | 0.216883 | -0.00798147 | REJECTED |
| SOL/USD:log150 | FRAGILE_SPIKE | False | -0.0258315 | -0.0277779 | -0.0297204 | 0.0105183 | 1 | 0.618302 | 0.217242 | -0.0138507 | REJECTED |
| SOL/USD:blend8 | FRAGILE_SPIKE | False | -0.155177 | -0.159578 | -0.16391 | 0.00198633 | 1 | 0.648014 | 0.0524931 | -0.00606353 | REJECTED |
| SOL/USD:blend8_rv20 | FRAGILE_SPIKE | False | -0.148221 | -0.152329 | -0.156415 | 0.000872746 | 1 | 0.646936 | 0.0013804 | -0.00451287 | REJECTED |
| AVAX/USD:sma20_100 | FRAGILE_SPIKE | False | 0.00698007 | 0.00496813 | 0.0029602 | 0.014902 | 1 | 0.410163 | 0.277957 | -0.0151482 | REJECTED |
| AVAX/USD:ema6_95 | FRAGILE_SPIKE | False | 0.1237 | 0.122577 | 0.121455 | 0.0251785 | 1 | 0.314631 | 0.343678 | -0.02844 | REJECTED |
| AVAX/USD:brk150 | FRAGILE_SPIKE | False | -0.100403 | -0.103097 | -0.105784 | 3.57502e-12 | 1 | 0.0748684 | -0.0934425 | -0.00657496 | REJECTED |
| AVAX/USD:donchian55_20 | MIXED | False | 0.14803 | 0.146882 | 0.145736 | 0.0275751 | 1 | 0.289276 | 0.346274 | -0.0308138 | REJECTED |
| AVAX/USD:rsi14 | FRAGILE_SPIKE | False | -0.44008 | -0.442315 | -0.444542 | 0.000782272 | 1 | 0.108255 | -0.242027 | 0.0245237 | REJECTED |
| AVAX/USD:rsi14_stop35 | FRAGILE_SPIKE | False | -0.482935 | -0.485514 | -0.48808 | 0.0004968 | 1 | 0.103362 | -0.27711 | 0.0283645 | REJECTED |
| AVAX/USD:log100 | FRAGILE_SPIKE | False | -0.0487888 | -0.0554241 | -0.062013 | 0.0110815 | 1 | 0.411744 | 0.223346 | -0.00676615 | REJECTED |
| AVAX/USD:log150 | FRAGILE_SPIKE | False | -0.0749848 | -0.0786775 | -0.0823554 | 0.00978178 | 1 | 0.294875 | 0.179483 | -0.00684766 | REJECTED |
| AVAX/USD:blend8 | FRAGILE_SPIKE | False | -0.141213 | -0.146113 | -0.15107 | 0.00391525 | 1 | 0.385184 | 0.0445042 | -0.00499372 | REJECTED |
| AVAX/USD:blend8_rv20 | FRAGILE_SPIKE | False | -0.0320983 | -0.0364953 | -0.0408706 | 0.00800812 | 1 | 0.396355 | 0.0707507 | -0.0136368 | REJECTED |
| LTC/USD:sma20_100 | MIXED | False | -0.10472 | -0.106509 | -0.108294 | 0.00600901 | 1 | 0.485925 | 0.122973 | -0.00111153 | REJECTED |
| LTC/USD:ema6_95 | MIXED | False | 0.0549995 | 0.053945 | 0.0528916 | 0.0182348 | 1 | 0.375539 | 0.223677 | -0.0217371 | REJECTED |
| LTC/USD:brk150 | FRAGILE_SPIKE | False | 0.109783 | 0.107566 | 0.105353 | 0.00695455 | 1 | 0.0140216 | 0.128618 | -0.0270822 | REJECTED |
| LTC/USD:donchian55_20 | FRAGILE_SPIKE | False | 0.0493963 | 0.0472996 | 0.0452071 | 0.0167306 | 1 | 0.361568 | 0.196832 | -0.0211904 | REJECTED |
| LTC/USD:rsi14 | MIXED | False | -0.245386 | -0.247646 | -0.2499 | 0.00160978 | 1 | 0.0365801 | -0.156556 | 0.0137551 | REJECTED |
| LTC/USD:rsi14_stop35 | MIXED | False | -0.245386 | -0.247646 | -0.2499 | 0.00160978 | 1 | 0.0365801 | -0.156556 | 0.0137551 | REJECTED |
| LTC/USD:log100 | MIXED | False | 0.0892121 | 0.0859494 | 0.0826964 | 0.0226634 | 1 | 0.385208 | 0.280994 | -0.0199192 | REJECTED |
| LTC/USD:log150 | FRAGILE_SPIKE | False | -0.0697267 | -0.0725133 | -0.0752916 | 0.00766167 | 1 | 0.448568 | 0.13934 | -0.00956794 | REJECTED |
| LTC/USD:blend8 | MIXED | False | -0.0912449 | -0.0960722 | -0.100873 | 0.00550842 | 1 | 0.430028 | 0.0695129 | -0.0100647 | REJECTED |
| LTC/USD:blend8_rv20 | MIXED | False | -0.0486466 | -0.05336 | -0.0580497 | 0.00629524 | 1 | 0.440689 | 0.0628338 | -0.013626 | REJECTED |
| LINK/USD:sma20_100 | MIXED | False | -0.135913 | -0.137639 | -0.139362 | 0.00632398 | 1 | 0.572195 | 0.185417 | 0.0100309 | REJECTED |
| LINK/USD:ema6_95 | FRAGILE_SPIKE | False | 0.168748 | 0.166412 | 0.164082 | 0.0371339 | 1 | 0.427652 | 0.410939 | -0.0303049 | REJECTED |
| LINK/USD:brk150 | FRAGILE_SPIKE | False | -0.0169042 | -0.0208287 | -0.0247376 | 0.00898946 | 1 | -0.0242139 | -0.0139768 | -0.0147217 | REJECTED |
| LINK/USD:donchian55_20 | FRAGILE_SPIKE | False | -0.194979 | -0.197391 | -0.199795 | 0.00295171 | 1 | 0.329479 | 0.00428198 | 0.00507911 | REJECTED |
| LINK/USD:rsi14 | MIXED | False | -0.281623 | -0.284491 | -0.287348 | 0.00183048 | 1 | 0.0562629 | -0.170757 | 0.0111562 | REJECTED |
| LINK/USD:rsi14_stop35 | MIXED | False | -0.281623 | -0.284491 | -0.287348 | 0.00183048 | 1 | 0.0562629 | -0.170757 | 0.0111562 | REJECTED |
| LINK/USD:log100 | MIXED | False | 0.126977 | 0.120236 | 0.113535 | 0.0300368 | 1 | 0.446405 | 0.388293 | -0.0222494 | REJECTED |
| LINK/USD:log150 | FRAGILE_SPIKE | False | 0.0510939 | 0.0468979 | 0.0427187 | 0.020229 | 1 | 0.478428 | 0.338265 | -0.0188593 | REJECTED |
| LINK/USD:blend8 | FRAGILE_SPIKE | False | -0.125991 | -0.130826 | -0.135672 | 0.00505919 | 1 | 0.439016 | 0.105662 | -0.00628101 | REJECTED |
| LINK/USD:blend8_rv20 | FRAGILE_SPIKE | False | -0.0326113 | -0.0373012 | -0.0419663 | 0.00832561 | 1 | 0.421586 | 0.0973501 | -0.0125435 | REJECTED |

## Go Allowlist Expansion Request

None. No eligible non-BTC/ETH result.

## Offline use

Run from the trusted checkout root with a fresh output directory. Use `python3 -m research.campaigns.batch3_cross_asset --lake DIR --manifest-sha256 HEX --confirm-untouched --out-dir OUT` only for a separately verified historical snapshot. The manifest pin covers the canonical lake payload. Optional `--rates CSV --rates-sha256 HEX` pins exact CSV bytes. The caller must establish origin and prior holdout isolation. Checksums cannot establish either. Preserve the reservation and reports. A fresh directory cannot prevent a deliberate rerun elsewhere. No Go allowlist edits, live activation or trading authority.
