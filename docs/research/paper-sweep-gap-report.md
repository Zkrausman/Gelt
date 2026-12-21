# Which crypto papers can Gelt express?

## Daily follow-up after #338

**2 of 17 papers have a representable daily BTC signal.** The other 15
remain outside this profile. Neither transfer reproduces the original
market and execution. Zero native qualifications, zero ranks, $0 spend.
The original hourly ledger below remains unchanged.

| Version and primary evidence | Frozen signal | What changes or stays excluded |
|---|---|---|
| [2511.00665v1](https://arxiv.org/pdf/2511.00665v1) §§3.1, 3.6 and Fig. 6 | Binance daily EMA 6 crosses above 95 to buy and below to close the long | Transfer to Alpaca BTC/USD with #338 EMA seeding. The authors optimized the pair on historical data. No local search. |
| [2206.00648v2](https://arxiv.org/pdf/2206.00648v2) §§3.2 and 5.3 | CryptoCompare aggregate daily SMA 7 crosses above 21 to buy and below to sell | Baseline only. The separate forecast arm buys at the same close and exits at the next close. It remains NOT_REPRESENTABLE. |
| [2009.12155v1](https://arxiv.org/pdf/2009.12155v1) §2 and Fig. 3 | Bitstamp hourly with prior-period selection of the next window pair | NOT_REPRESENTABLE. A fixed daily SMA changes both the clock and selection rule. |

Both packets declare `adaptation: "long_only_cash"`. No short was inferred.
A cross out of equality counts. Equality itself holds the target. Execution
uses D open through D−2 close, 25 bp taker per side and 5 or 10 bp adverse
slippage. The [protocol](../specs/FLEET-523.md) resets each book annually
and replays 152 prior days for indicator state. The 2,180 daily bars per
asset include 2021 warm-up and 1,815 scored days. These retrospective
folds overlap prior research and cannot establish prospective performance.

### BTC/USD after fees

Both transfers beat annual-reset holding and trailed the #337 SMA level
rule. EMA also beat the daily BRK150 proxy. Neither beat holding in 2023
or 2024. Stress turned the 2026 SMA 7/21 gain into a loss. The ETH/USD
[controls](real-btc-eth-benchmark.md) were reproduced separately. No ETH
transfer was compiled.

Combined percentages through Dec 20, 2026. Stress doubles slippage.
Drawdown and lagged regime returns use baseline costs. Bull, bear and
chop contain 501, 419 and 895 days respectively.

| Daily rule | Net | Stress net | Max drawdown | Bull | Bear | Chop |
|---|---:|---:|---:|---:|---:|---:|
| Hold per year | −2.49 | −2.98 | 66.99 | 130.58 | −36.60 | −33.30 |
| BRK150 proxy | 23.67 | 17.28 | 20.25 | 37.61 | 0.00 | −10.13 |
| SMA20/100 level | 94.26 | 91.75 | 40.90 | 136.98 | 12.55 | −27.17 |
| EMA 6/95 cross | 49.65 | 47.13 | 29.13 | 79.20 | 0.00 | −16.49 |
| SMA 7/21 cross | 12.40 | 7.13 | 53.64 | 54.68 | −22.84 | −5.82 |

| Net % | 2022 | 2023 | 2024 | 2025 | 2026 partial |
|---|---:|---:|---:|---:|---:|
| EMA 6/95 | −11.79 | 39.66 | 16.50 | 4.34 | −0.07 |
| EMA 6/95 stress | −11.88 | 38.96 | 16.03 | 4.03 | −0.47 |
| SMA 7/21 | −46.75 | 47.83 | 78.73 | −20.21 | 0.14 |
| SMA 7/21 stress | −47.28 | 46.36 | 77.13 | −21.09 | −0.66 |

The [two daily traces](../../research/intake/paper-daily.jsonl) verify
structural fields only. Both full claim checks are UNVERIFIABLE.
The hourly batch rejected both envelopes as invalid_packet before
FLEET-499. The daily comparison grants no qualification.

## Original #336 hourly sweep

**17 independent papers reviewed · 0 representable · 17 NOT_REPRESENTABLE · 17 real-source traces · $0 paid model cost.**
No faithful packets, compiled research candidates, causal replays, verified performance claims,
scores or ranks. Native evidence is **NOT_PROVED**. No authorized pinned tape and plan were supplied.

### Four most common missing primitives

Each count is the number of distinct papers whose examined rules need the primitive.
A paper can appear in several rows, but multiple arms and versions count once per row.
The numbers refer to the source ledger below. Full unlock means adding just that
primitive would suffice for a faithful packet under the remaining frozen constraints.

| Primitive | All 17 | Core 15 | Full unlock | Papers |
|---|---:|---:|---:|---|
| Daily decision or rebalance boundary (`daily_clock`) | 9 | 8 | 0 | 1, 2, 5, 10, 11, 12, 14, 15, 16 |
| Negative target exposure (`signed_position`) | 8 | 7 | 0 | 2, 4, 6, 9, 10, 11, 12, 13 |
| Coordinated leg or portfolio weights (`joint_weights`) | 8 | 7 | 0 | 9, 10, 11, 12, 13, 14, 15, 16 |
| Two moving-average operands (`ma_pair`) | 5 | 4 | 0 | 1, 3, 4, 5, 6 |

A daily boundary has the widest reach. A 24-hour lag still evaluates every hour.
Five studies (9–13) need both signed positions and coordinated weights. Even those two
changes together leave spread estimation, universe selection or timing unresolved.
The next three primitives tie at three studies each (cross events, weekly scheduling,
risk optimization). Counts describe coverage of this sample, not strategy merit.

### Source ledger

Every row is **NOT_REPRESENTABLE**. Links pin the reviewed version. Dates are
arXiv version dates. The [JSONL](../../research/intake/public-sweep.jsonl) adds
titles, PDF hashes, section references, rule paraphrases and machine-readable gaps.

| # | arXiv | Date | Why translation stops |
|---:|---|---|---|
| 1 | [2511.00665v1](https://arxiv.org/abs/2511.00665v1) | 2025-11-01 | Binance daily EMA 6/95 requires previous and current relative order. |
| 2 | [1506.01513v2](https://arxiv.org/abs/1506.01513v2) | 2015-09-24 | Bitfinex daily momentum branches on holdings and can short at the observed price. |
| 3 | [2009.12155v1](https://arxiv.org/abs/2009.12155v1) | 2020-09-25 | Hourly Bitstamp crosses need two rolling averages and walk-forward window selection. |
| 4 | [2602.10785v1](https://arxiv.org/abs/2602.10785v1) | 2026-02-11 | Intraday EMA fitting changes parameters and flips exposure through zero. |
| 5 | [2206.00648v2](https://arxiv.org/abs/2206.00648v2) | 2023-10-21 | Daily 7/21 baseline needs crossing state. The forecast arm also needs same-close entry and timed exit. |
| 6 | [2512.22476v3](https://arxiv.org/abs/2512.22476v3) | 2026-08-07 | Four-hour perpetuals need funding and signed positions. The breakout blend is incompletely disclosed. |
| 7 | [1911.11819v2](https://arxiv.org/abs/1911.11819v2) | 2019-11-28 | Hourly Coinbase decisions require on-chain inputs, retrained SVM margins and position stops. |
| 8 | [2608.21888v1](https://arxiv.org/abs/2608.21888v1) | 2026-08-22 | The 15-minute candle model measures reversal without a full entry and exit policy. |
| 9 | [2109.10662v1](https://arxiv.org/abs/2109.10662v1) | 2021-09-22 | BitMEX pairs need fitted spreads, opposing legs and quote fills. Exit prose and inequalities disagree. |
| 10 | [2307.13832v1](https://arxiv.org/abs/2307.13832v1) | 2023-07-25 | Daily feature spreads need weighted z-scores, stationarity tests, stateful bands and volatility sizing. |
| 11 | [2108.11921v1](https://arxiv.org/abs/2108.11921v1) | 2021-08-26 | Peer communities drive daily quartile baskets. The end-of-sample screen lacks point-in-time proof. |
| 12 | [1903.06033v2](https://arxiv.org/abs/1903.06033v2) | 2019-04-02 | Prior-day losers share a long allocation against a BTC hedge. Spot is a proxy for the short. |
| 13 | [2601.07664v3](https://arxiv.org/abs/2601.07664v3) | 2026-07-16 | The weekly momentum factor sorts five-week returns into long and short baskets. |
| 14 | [2501.12841v3](https://arxiv.org/abs/2501.12841v3) | 2025-11-27 | Rolling covariance and pretrade weights enter cost-aware minimum variance sizing. |
| 15 | [2009.04461v2](https://arxiv.org/abs/2009.04461v2) | 2020-09-16 | Equal risk contributions need cross-asset optimization under varying liquidity limits. |
| 16 | [2010.08900v1](https://arxiv.org/abs/2010.08900v1) | 2020-10-18 | Joint tail scenarios feed a daily Foster–Hart optimizer with a turnover cost variant. |
| 17 | [2506.11921v1](https://arxiv.org/abs/2506.11921v1) | 2025-06-13 | Minute grid resets depend on rung crossings, retained inventory and partial sizing. |

### Evidence boundaries

Herbert's six public research lanes supplied leads. All 17 PDFs returned HTTP 200
on paced, sequential reads. The core includes papers listed or cross-listed in
q-fin.TR, PM or ST. The trace subject gives one qualifying category where available.
Rows 1 (CP) and 13 (PR) are adjacent. Earlier or overlapping work 1802.03708
and 1811.07860 adds no votes to rows 11 and 12 respectively.

[FLEET-498](../specs/FLEET-498.md) fixes Alpaca BTC/USD, hourly completed bars
and one close ratio against constants. SELL exits a long. No venue substitution,
retiming, invented parameters or outcome-based repairs were used.

The public-sweep-v1 records preserve the FLEET-517 refusal and claim fields.
A fixed extractor supplied the reviewed refusals to
`harness.attempts`. Each base row passed `trace_line` before adding public
provenance and replacing fixture labels. The extended `trace_line` validator accepts the final
public rows only as refusals with no observations. Expected asset and timeframe describe the source.
With no packet there are no observations, so all 17 checks are UNVERIFIABLE.
Separate CLI smoke runs used invented bars only and contributed zero public rows.

Public reading supports these paraphrases. Paper redistribution, provider
data use, native replay and training rights each require separate evidence.
No provider data, paper text dumps or companion code are included.
