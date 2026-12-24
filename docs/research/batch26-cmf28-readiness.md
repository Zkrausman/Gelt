# Batch 26 · Crypto CMF28 readiness

**AWAITING_VOLUME_PROJECTION · NOT_QUALIFIED · ROUTE_SHADOW_ONLY · tier3_locked: true**

**No historical score is available.** The existing Coinbase and Alpaca
daily Train+Val projections provide OHLC without native volume. This
run opened neither cache. No approved volume source or projection pin
was supplied. Historical net return, drawdown, trade count and breaker
counts are unknown. The [machine receipt](batch26-cmf28-readiness.json)
records a null historical result.

## What would change the decision?

The next input needed is a separately approved, venue-specific projection
with dense daily native base-asset volume. All bars must precede
2025-09-11 00:00 UTC. The [projection contract](../specs/FLEET-732.md)
binds an externally pinned input to immutable objects. A matching digest
establishes byte identity. Authenticating the venue and volume provenance
still requires independent evidence. No historical cache was inspected,
repaired or created for this report.

## Frozen comparison

At the UTC open on day t, use exactly 28 daily bars from t−29 through
t−2, inclusive. Compare the highest strictly positive score among the
supplied symbols for one venue, breaking ties alphabetically. Stay in
cash if no score is positive. Repeat each rule with a one-day execution
delay, keeping its original decision window.

| Rule | Score over those same bars |
|---|---|
| CMF28 | Sum of volume times close location, divided by total volume |
| Unweighted | Arithmetic mean of close location |
| Price only | Last close divided by first open, minus one |

Close location is (2C − H − L) / (H − L). A flat bar contributes zero
to the numerator and its full native volume to the denominator. An
explicit zero volume, a missing volume field or a missing day invalidates
the projection. A zero total makes CMF undefined. The harness never
extends the window, fills a gap or turns invalid input into a cash signal.

## What must a completed trade earn?

The $225 sleeve includes entry costs. Each purchase requires $150 gross.
A switch sells the old position before buying the new one. The 150 bp
target applies to net return on the cash spent entering a trade. It
cannot filter a signal using the future sale price.

| 2× cost per side | Exact gross bp needed | Minimum whole bp |
|---:|---:|---:|
| 40 bp | 57650/249 | **232** |
| 50 bp | 50150/199 | **253** |

For a cost of f bp on both entry and exit, the required gross move in
basis points is 10,150 × (10,000 + f) / (10,000 − f) − 10,000. Both
stress cases apply to both venues. They are scenario assumptions.

## Synthetic evidence

An invented window with 27 unit-volume lows and one high of volume
81 gives CMF **1/2**, unweighted **−13/14** and price-only **0** when
the first open equals the last close. The controls can therefore
select a different asset. Fixtures also bracket both fee hurdles and
the exact entry floor. These checks establish arithmetic and timing
only. There is no evidence yet for expected performance or activation.
