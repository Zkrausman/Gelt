---
ticket: FLEET-684
status: NOT_QUALIFIED
scope: Train+Val
tier3_locked: true
route: ROUTE_SHADOW_ONLY
---

# Batch 15 crypto backup bench

The volatility filter and dual momentum met the descriptive cost, turnover
and venue screens at both allocations and delays. Neither result establishes
qualification. Dual momentum crossed the peak drawdown threshold in both
combined books at 2×. Even the volatility filter crossed it twice in the
undelayed Coinbase standalone account. The slower breakout delivered only
12 Alpaca sides against the required 15. Six to eighteen trips per venue
leave substantial uncertainty about average returns.

## Frozen experiment

Run `python3 -m research.campaigns.batch15_crypto_regime_bench_trainval`
from the checkout root without arguments. Its socket audit hook rejects
network activity. The only other changes are this report and
`research/campaigns/test_batch15_crypto_regime_bench_trainval.py`.
The strategy code was committed at `3280058` before scoring.

* `crypto_donchian_80_30` uses the strongest strict breakout over 80 prior
  closes and exits below the previous 30 closes.
* `crypto_55_20_volcap` keeps the Batch 9 winner only if its last 20 daily
  simple close returns have population standard deviation strictly below
  4%. This entry-only check compares exact variances. No fallback winner.
* `crypto_dual_30_90_mom` starts at open index 91 and repeats every 14
  days. Require positive 30- and 90-day close returns and rank by their
  equal-weight mean. Hold the selected asset until the next decision,
  or stay in cash when none pass. Symbol order breaks ties.

Use completed closes, exact Fraction balances and next-open fills. The
lag case delays each book one additional available session using Batch 10
signal timing. Liquidate on the final open. Respect the $150 entry floor,
$50 deadband, one-session minimum, $10 exit guard and 15/25 bps crypto
fees at 1×, 2× and 3×. The $225 case adds $225 Macro-6 120-session ETF
with 5/5 bps scaled costs and $50 cash. The $450 standalone keeps $50 cash.
Batch 9 audits count breach episodes without changing subsequent trades.
No inventory, service, qualification or allocation changes.

Each closed trip divides net proceeds by fee-inclusive spend and subtracts
one. Both venues must average at least 150 bps at 2×. At every cost require
at most 30 closed trips per 365 elapsed days both annualized and in any
rolling year. Batch 9 concordance uses crypto sleeve returns, at least 160
intervals, at least 15 Alpaca sides, 80% active position agreement and
0.80 correlation at 1× plus positive Alpaca mean daily returns at all costs.
The 1× matches were 362/390, 375/390 and 479/479 respectively without delay.

## Offline receipt

Batch 11 validates private cutoff headers and inventories before reading
payloads. Only the three named directories were mounted read-only. The
window was [2023-03-05, 2025-09-11) UTC with 921 bars per crypto symbol,
zero gaps or later bars and no holdout materialization. Macro history
includes the pinned warmup. Manifest identities follow.

| Directory | SHA-256 |
|---|---|
| trainval-macro-etf-6-1d | `165c03412c7f95dc1b7c49aee76907492cfc0f7030984a6d7539fee3d8d5b5cf` |
| trainval-coinbase-1d-pre20250911 | `ecfef6fe9bbc2fdce94339073b2fecd17b0f793f0cfc8cd4a1d1009f05754733` |
| trainval-alpaca-1d-pre20250911 | `af5b81babbdb13bccfdcda77f7bae2de7fa53c7df53c89840736c44950baef07` |

The 149756-byte JSON stdout including newline has SHA-256
`5db3886a64a9fa89e74f064c623257d16a3a7b02a0da87feca7977cb87e6795a`.
It includes crypto payload hashes, ETF calendar hash and all three fee
tiers. The table shows 2× results truncated to six decimal places. Account
columns use $500 including reserve. Sleeve net uses only crypto capital.
H/P counts floor and peak breach episodes.

| Rule | Venue | USD | Lag | Trips | Per year | Max 365 | Mean bps | Sleeve net % | Account net % | Account DD % | H/P |
|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| 55_20_volcap | alpaca | 225 | 0 | 8 | 3.173913 | 5 | 1867.976493 | 148.888019 | 106.025386 | 10.487828 | 0/0 |
| 55_20_volcap | coinbase | 225 | 0 | 9 | 3.570652 | 6 | 1553.012980 | 139.206507 | 101.668706 | 10.485604 | 0/0 |
| 55_20_volcap | alpaca | 450 | 0 | 8 | 3.173913 | 5 | 1867.976493 | 148.888019 | 133.999217 | 13.387363 | 0/0 |
| 55_20_volcap | coinbase | 450 | 0 | 9 | 3.570652 | 6 | 1553.012980 | 139.206507 | 125.285856 | 15.109816 | 0/2 |
| 55_20_volcap | alpaca | 225 | 1 | 8 | 3.173913 | 5 | 1888.499517 | 150.751656 | 101.765683 | 12.059114 | 0/0 |
| 55_20_volcap | coinbase | 225 | 1 | 9 | 3.570652 | 6 | 1598.112746 | 143.493385 | 98.499461 | 12.060424 | 0/0 |
| 55_20_volcap | alpaca | 450 | 1 | 8 | 3.173913 | 5 | 1888.499517 | 150.751656 | 135.676490 | 12.431532 | 0/0 |
| 55_20_volcap | coinbase | 450 | 1 | 9 | 3.570652 | 6 | 1598.112746 | 143.493385 | 129.144047 | 14.111859 | 0/0 |
| donchian_80_30 | alpaca | 225 | 0 | 6 | 2.380434 | 3 | 2343.071624 | 139.207210 | 101.669022 | 10.960882 | 0/0 |
| donchian_80_30 | coinbase | 225 | 0 | 7 | 2.777173 | 4 | 1853.933519 | 128.390118 | 96.801331 | 10.958818 | 0/0 |
| donchian_80_30 | alpaca | 450 | 0 | 6 | 2.380434 | 3 | 2343.071624 | 139.207210 | 125.286489 | 14.537674 | 0/0 |
| donchian_80_30 | coinbase | 450 | 0 | 7 | 2.777173 | 4 | 1853.933519 | 128.390118 | 115.551106 | 14.550440 | 0/0 |
| donchian_80_30 | alpaca | 225 | 1 | 6 | 2.380434 | 3 | 2520.643381 | 150.369571 | 101.593744 | 12.605722 | 0/0 |
| donchian_80_30 | coinbase | 225 | 1 | 7 | 2.777173 | 4 | 2053.698915 | 142.889907 | 98.227895 | 12.605363 | 0/0 |
| donchian_80_30 | alpaca | 450 | 1 | 6 | 2.380434 | 3 | 2520.643381 | 150.369571 | 135.332614 | 12.509830 | 0/0 |
| donchian_80_30 | coinbase | 450 | 1 | 7 | 2.777173 | 4 | 2053.698915 | 142.889907 | 128.600916 | 12.488790 | 0/0 |
| dual_30_90_mom | alpaca | 225 | 0 | 18 | 7.141304 | 10 | 487.271336 | 79.968038 | 75.011395 | 19.108577 | 0/1 |
| dual_30_90_mom | coinbase | 225 | 0 | 18 | 7.141304 | 10 | 489.553811 | 80.478733 | 75.241208 | 19.120447 | 0/2 |
| dual_30_90_mom | alpaca | 450 | 0 | 18 | 7.141304 | 10 | 487.271336 | 79.968038 | 71.971235 | 35.579833 | 1/16 |
| dual_30_90_mom | coinbase | 450 | 0 | 18 | 7.141304 | 10 | 489.553811 | 80.478733 | 72.430860 | 35.548245 | 1/16 |
| dual_30_90_mom | alpaca | 225 | 1 | 18 | 7.141304 | 10 | 462.013523 | 72.123249 | 66.382899 | 21.521168 | 0/4 |
| dual_30_90_mom | coinbase | 225 | 1 | 18 | 7.141304 | 10 | 459.413211 | 71.625662 | 66.158985 | 21.530110 | 0/4 |
| dual_30_90_mom | alpaca | 450 | 1 | 18 | 7.141304 | 10 | 462.013523 | 72.123249 | 64.910924 | 34.694670 | 3/20 |
| dual_30_90_mom | coinbase | 450 | 1 | 18 | 7.141304 | 10 | 459.413211 | 71.625662 | 64.463096 | 34.771167 | 3/20 |

`python3 -m unittest research/campaigns/test_batch15_crypto_regime_bench_trainval.py`
passed six offline tests covering exact round trips, lag, dust refusal,
signal boundaries, cross-venue agreement and disagreement, pin failures,
socket denial and CLI overrides. No market data was committed.
