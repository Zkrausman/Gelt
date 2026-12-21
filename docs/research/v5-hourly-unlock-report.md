# Hourly v5 and Batch 1

**0 of 17 faithful translations.** Annualized turnover and fee drag for
each paper are **N/A**. No paper generated a trade trace. Treating missing
traces as zero activity would understate unknown costs. No native evidence,
qualification, ranking, parameter search or paid calls.

## Source screen

Run `python3 research/intake/v5_hourly.py` from the checkout root.
The screen pins the exact [Batch 1 JSONL](../../research/intake/public-sweep.jsonl)
and removes the moving-average pair and crossover gaps. A session limits
entry hours but cannot resample candles. A close-confirmed ATR trail cannot
stand in for an arbitrary source stop. Each row below gives at least one
remaining blocker using the original [sweep numbering](paper-sweep-gap-report.md).
The command prints every remaining gap.

| Papers | Why v5 still cannot reproduce the rule |
|---|---|
| 1, 2, 5 | Daily decisions. The daily EMA and SMA transfers in the earlier report would change clock if run hourly. |
| 3 (2009.12155v1) | Hourly SMA crosses are available. Walk-forward window selection and Bitstamp input are missing. |
| 4 (2602.10785v1) | Intraday parameter refits and signed exposure are missing. |
| 6 | Four-hour funded perpetuals and a partly specified blend. |
| 7 (1911.11819v2) | Hourly Coinbase decisions require as-of on-chain features, SVM refits and source-specific stops. |
| 8 | Quarter-hour reversal model without a complete trade policy. |
| 9–13 | Joint long and short legs, including fitted spreads or cross-sectional baskets. |
| 14–16 | Portfolio optimization and joint sizing. |
| 17 | Minute-level grid resets and partial inventory. |

## Synthetic cost control only

The [protocol](../specs/FLEET-553.md) exercises all five votes. A synthetic
reversal at phase 17 exercises the stop. Six entries and five stop exits
occur in 184 scored hours. The final long remains open, with no invented
terminal close. Go and Python matched exactly on 552 hourly rows across
three runs, including every raw signal, stop, position, fill and fee.

| Adverse bp per side | One-way turnover ×/yr | Taker drag bp/yr | Slippage bp/yr |
|---:|---:|---:|---:|
| 5 | 523.70 | 13,092.39 | 2,618.48 |
| 10 | 523.70 | 13,092.39 | 5,236.96 |
| 15 | 523.70 | 13,092.39 | 7,855.43 |

Turnover sums absolute changes of the binary long target. Each side
counts once, giving 11 × 8,760 / 184 per year. Multiplying that rate by
25 bp or the adverse spread gives an additive budget on a unit of
traded notional. The replay charges 25 bp on each slipped fill. These
figures extrapolate a short artificial cycle and can exceed 10,000 bp.
They do not measure compounded losses or predict paper performance.
