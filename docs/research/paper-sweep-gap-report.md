# Which crypto papers can Gelt express?

**17 independent papers reviewed · 0 representable · 17 NOT_REPRESENTABLE · 17 real-source traces · $0 paid model cost.**
No faithful packets, compiled research candidates, causal replays, verified performance claims,
scores or ranks. Native evidence is **NOT_PROVED**. No authorized pinned tape and plan were supplied.

## Four most common missing primitives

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

## Source ledger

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

## Evidence boundaries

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
