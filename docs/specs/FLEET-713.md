---
ticket: FLEET-713
base: 181f7d1b159e834f6c056ad3d847f09f40cb9372
title: Point-in-time macro signal readiness
tier: 1
evidence: synthetic
status: NOT_QUALIFIED
readiness: AWAITING_POINT_IN_TIME_DATA
tier3_locked: true
route: ROUTE_SHADOW_ONLY
---

# Batch 21 · Point-in-time macro signals

## Decision

Neither hypothesis has historical evidence here. The release archives,
first-print provenance and matching price histories have not been supplied.
No market data, credentials or provider calls are needed to reproduce
this readiness package. No qualification, Holdout use, orders or activation.

## Reproduce

Run from the repository root. The default and Markdown modes do not read
stdin. The evaluator accepts a normalized bundle on stdin only. No path
argument, automatic retrieval, current clock or default price history.

```sh
python3 -m research.campaigns.batch21_vintage_macro_signals
python3 -m research.campaigns.batch21_vintage_macro_signals --markdown
python3 -m unittest research.campaigns.test_batch21_vintage_macro_signals -v
```

For a separately authorized, normalized pre-cutoff bundle, pipe JSON to
`python3 -m research.campaigns.batch21_vintage_macro_signals --stdin`.
The evaluator labels the supplied evidence SUPPLIED_UNVERIFIED. It
cannot establish the authenticity of a claimed publication timestamp,
series, release type, session calendar or price. Preserve the original
publications and independently verify those claims before empirical use.
The tests supply invented records only.

## Input contract

One UTF-8 JSON object up to 8 MiB, exactly four arrays. Reject duplicate
keys, unexpected fields, numeric floats, nonfinite values and ambiguous
dates. Every release, reference date and decision must precede
2025-09-11T00:00:00Z. Timestamps require UTC Z and seconds, optionally
one to six fractional digits. Dates use YYYY-MM-DD. Positive prices and
index levels are decimal strings. Invalid input refuses the entire run
with NOT_SCORED and no stdout. Missing or stale signal evidence selects
cash, never an inferred publication, quote or revision.

| Array | Exact row fields | Constraints |
|---|---|---|
| cftc | market, trader_class, release_kind, report_date, published_utc, long, short, open_interest | BTC, leveraged_money, initial. Nonnegative integer counts or digit strings. Each side at most positive open interest. |
| cpi | series_id, date, realtime_start, value, release_kind | CPIAUCNS. Month-start reference date, actual release date, level and explicit initial or revision label. |
| btc_opens | open_utc, BTC | Increasing daily UTC midnights. |
| etf_opens | open_utc, GLD, XLE | Increasing weekday opens at 13:30Z or 14:30Z. Maximum gap four calendar days. |

Price panels require 2–10,000 complete opens each. The ETF clock check is
a shape and gap check. It cannot certify exchange holidays, DST or omitted
sessions. Each supplied window starts flat and ends with a forced sale on
its last open. Publish no performance for the readiness-only run.

## Causal and accounting conventions

- CFTC uses only the two latest actual publication instants strictly
  before an open, ordered independently of input order. Reject duplicate
  report dates or publication times and releases on or before the report
  date. Require consecutive seven-day reports, each released within
  seven calendar days of its report. Latest release age at most ten days,
  latest report age at most fourteen days. These are conservative
  research limits. Missing weeks and excessive delays require cash.
- Compute net share as (long − short) / open interest. Check strictly
  positive change every fourteen days on the Friday phase anchored
  2023-03-10. Keep the instruction between checks unless evidence
  expires, then exit. A delayed release cannot create an off-cycle buy.
- Use CPIAUCNS first prints from the following calendar month. Require
  explicit labels even for the earliest row. Revision-only months never
  backfill gaps. Only release dates strictly earlier than the decision
  date qualify. The latest known reference month m must be at most two
  months back and its first print at most 45 days old. Revisions cannot
  refresh that clock. Require original levels at m, m−12, m−3 and m−15.
- Hold GLD and XLE together only when YoY at m is at least 4% and
  strictly exceeds YoY at m−3. Check each ETF open. Split entry dollars
  equally without rebalancing. The gate alone specifies no relative rank.
- Run independent $225 sleeves. Size from the lesser of remaining cash
  and $225 including entry fees. No borrowing or replenishment. Require
  $150 BTC or $100 per ETF leg before fees. Count BTC entries as trips,
  capped at 30 per trailing 365 days. Count each ETF buy and sale against
  60 switches over the same period, reserving both exits before entry.
  Always allow liquidation. Value positions at supplied opens. Check
  exact cash plus marked holdings and fees at every event.
- Use fractions.Fraction throughout. With 50 bp each side, zero net
  requires 20000/199 bp gross. The 150 bp net threshold from the
  [intake rule](../../research/agent_discover/intake_cards.py) requires
  50150/199 bp gross, hence 253 bp in whole increments. ETF stress doubles
  5, 10 and 15 bp each side. See the report for exact fee break-even.
  These are hurdle calculations, independent of future returns.

## Completion

- `research/datalake/vintage_cftc.py` and
  `research/datalake/vintage_alfred_cpi.py` decode normalized releases.
- `research/campaigns/batch21_vintage_macro_signals.py` and
  `research/campaigns/test_batch21_vintage_macro_signals.py` implement
  the offline runner and tests.
- This spec, the [readiness report](../research/batch21-vintage-macro-readiness.md)
  and [JSON](../research/batch21-vintage-macro-readiness.json) complete the change.

All 13 focused tests and 18 intake and Batch 18 regressions passed.
The CLI reproduced both reports byte for byte and matched the in-memory
synthetic evaluator. Tests cover delayed and equal-time publication,
later CPI revisions, missing anchors, stale clocks, exact thresholds,
turnover limits, cash conservation and refusal of cutoff violations.
