# Batch 4 | Synthetic ensemble campaign

**SYNTHETIC_GATE_FAILED** · Four prespecified trials · One synthetic holdout evaluation

No verified untouched six-asset historical panel was available. Historical metrics are withheld. This experiment measures behavior on generated data only. It cannot establish market edge or authorize promotion.

Protocol frozen in `3371051deb0652e7cf6d84848587dd1509a37c26` before evaluation. Protocol SHA-256 `357eb7f44a4c3473af1ae9d7e25ad4b10b828b23f159180cc8b3c703f0e589a6`. Input holdout SHA-256 `d374ae86a57cbcce8c443c511576159f1f10e210ece111627ae1ab3ca0de0fa6`.

Scored 365 UTC days from 2030-06-02T00:00:00Z through 2031-06-01T00:00:00Z after 152 warmup days. Dates are synthetic labels. Separate random streams generate warmup and holdout. Daily bars aggregate 24 hourly bars. A shared Gaussian shock and independent coin shocks drive prices. No fitting or parameter search.

BTC hourly v5 Donchian 24/12 uses the last completed hour and the next open. Weekly six-coin raw momentum rotation uses K=2 and buffer=1. AB follows the rotation engine's 50/50 BTC SMA and ETH breakout control. Mix starts with half in each candidate. Overlay starts with half in AB and a quarter each in hourly and rotation. Sleeves drift independently. All books pay 25 bp taker per side and 5/10/15 bp adverse slippage. Terminal holdings are marked, with no exit fee.

## Daily results

Net and maximum close drawdown are fractions. Sharpe uses sample deviation, zero cash yield and √365. Deltas subtract AB. Lower drawdown is better.

| Cost | Book | Trades | Net | Sharpe | Max DD | Δ Sharpe | Δ DD |
|---|---|---:|---:|---:|---:|---:|---:|
| 1x | hourly | 302 | -0.66679 | -3.49993 | 0.71084 | -3.04026 | 0.48614 |
| 1x | rotation | 51 | 0.07917 | 0.39178 | 0.25706 | 0.85144 | 0.03236 |
| 1x | ab | 32 | -0.09916 | -0.45966 | 0.22470 | 0.00000 | 0.00000 |
| 1x | mix | 353 | -0.29381 | -1.15955 | 0.37528 | -0.69988 | 0.15058 |
| 1x | overlay | 385 | -0.19648 | -1.00908 | 0.28984 | -0.54942 | 0.06514 |
| 2x | hourly | 302 | -0.71349 | -3.94051 | 0.74849 | -3.44015 | 0.51868 |
| 2x | rotation | 51 | 0.06548 | 0.35519 | 0.25924 | 0.85555 | 0.02943 |
| 2x | ab | 32 | -0.10624 | -0.50037 | 0.22981 | 0.00000 | 0.00000 |
| 2x | mix | 353 | -0.32400 | -1.30525 | 0.39892 | -0.80488 | 0.16911 |
| 2x | overlay | 385 | -0.21512 | -1.12502 | 0.30413 | -0.62465 | 0.07432 |
| 3x | hourly | 302 | -0.75364 | -4.36678 | 0.78124 | -3.82601 | 0.54638 |
| 3x | rotation | 51 | 0.05196 | 0.31861 | 0.26141 | 0.85939 | 0.02655 |
| 3x | ab | 32 | -0.11324 | -0.54077 | 0.23486 | 0.00000 | 0.00000 |
| 3x | mix | 353 | -0.35084 | -1.43629 | 0.41983 | -0.89552 | 0.18497 |
| 3x | overlay | 385 | -0.23204 | -1.23187 | 0.31700 | -0.69109 | 0.08214 |

## Prespecified gates

Require PBO <0.5, SPA and White RC <=0.05 vs AB for all four columns jointly, overlay-only SPA and RC <=0.05 and strictly better overlay Sharpe and smaller drawdown at EVERY cost. Undefined metrics or fewer than 15 trades in any column withhold inference. CSCV S=8, stationary bootstrap seed 552, mean block 10, 2000 draws.

All scored days enter CSCV and the paired tests against AB. Sensitivity tiers are required jointly. PBO is descriptive when trade counts are insufficient. No winner is selected.

| Cost | PBO | Family SPA / RC | Overlay SPA / RC | Pass |
|---|---:|---|---|---|
| 1x | 0.07143 | 0.31484 / 0.39580 | 1.00000 / 1.00000 | False |
| 2x | 0.07143 | 0.32134 / 0.40880 | 1.00000 / 1.00000 | False |
| 3x | 0.07143 | 0.32534 / 0.42129 | 1.00000 / 1.00000 | False |

## Conditional diagnostics

Prior BTC 30-day return: bull >5%, bear <-5%, otherwise sideways.
Returns within each slice are concatenated in order, omitting other days. The JSON contains all slice metrics and per-tier Pearson matrices. Null indicates an undefined statistic or unavailable path.

| Cost | Slice | Days | Overlay net | AB net | Overlay–AB correlation (all days) |
|---|---|---:|---:|---:|---:|
| 1x | bull | 125 | -0.00906 | -0.01738 | 0.82059 |
| 1x | bear | 119 | -0.10292 | 0.06054 | 0.82059 |
| 1x | sideways | 121 | -0.09611 | -0.13555 | 0.82059 |
| 2x | bull | 125 | -0.02056 | -0.02307 | 0.82028 |
| 2x | bear | 119 | -0.10703 | 0.06037 | 0.82028 |
| 2x | sideways | 121 | -0.10260 | -0.13722 | 0.82028 |
| 3x | bull | 125 | -0.03141 | -0.02870 | 0.81989 |
| 3x | bear | 119 | -0.11061 | 0.06021 | 0.81989 |
| 3x | sideways | 121 | -0.10853 | -0.13888 | 0.81989 |

## Separate synthetic stress paths

Separate BTC stress with five synthetic peer paths. Daily BTC bars interpolated O-L-H-C over three eight-hour legs, assumed order only. Add 22.5 bp per side across entire spread scenario for excess half-width. Withhold outage/stale paths, no gap filling or fresh marks.
The spread overlay is a whole-path cost sensitivity. No event-specific execution, partial fills or volume constraint is inferred. Drawdowns below measure daily closes over the full scored stress path, excluding warmup, and can miss within-day wicks.

| Scenario | Cost | Overlay DD | AB DD | Overlay net |
|---|---|---:|---:|---:|
| crash | 1x | 0.15577 | 0.00000 | -0.15243 |
| crash | 2x | 0.15779 | 0.00000 | -0.15471 |
| crash | 3x | 0.15978 | 0.00000 | -0.15694 |
| bear | 1x | 0.06943 | 0.04465 | -0.00920 |
| bear | 2x | 0.07277 | 0.04756 | -0.01558 |
| bear | 3x | 0.07607 | 0.05044 | -0.02189 |
| spread | 1x | 0.08010 | 0.00341 | -0.07869 |
| spread | 2x | 0.08493 | 0.00366 | -0.08358 |
| spread | 3x | 0.08965 | 0.00391 | -0.08837 |
| flash | 1x | 0.05191 | 0.00000 | -0.04973 |
| flash | 2x | 0.05571 | 0.00000 | -0.05388 |
| flash | 3x | 0.05955 | 0.00000 | -0.05796 |
| chop | 1x | 0.05817 | 0.00165 | -0.03542 |
| chop | 2x | 0.06149 | 0.00192 | -0.04016 |
| chop | 3x | 0.06485 | 0.00219 | -0.04484 |
| outage | WITHHELD | — | — | — |
| stale | WITHHELD | — | — | — |

## Reproduction boundary

The registered command is `python3 -m research.campaigns.batch4_ensemble --release`. It refuses an existing JSON or Markdown report. Preserve both files and the commit history. This is a local write-once guard, not a global ledger. Run `python3 -m unittest discover -s research/campaigns` for separate fixtures. The Python v5 subset was not compared with Go on this panel. No private tapes, provider reads, trading or paid calls were used.
