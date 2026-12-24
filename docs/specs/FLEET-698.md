---
ticket: FLEET-698
base: 3b8d98d872f94a73ddd7e8c32c104480a8b75e2f
scope: Train+Val
status: NOT_QUALIFIED
tier3_locked: true
route: ROUTE_SHADOW_ONLY
---

# Batch 18 · Volatility cap and low-volatility ETF sensitivity

## Frozen protocol

Use the Batch 15 private Train+Val loader, authenticated ETF sessions and
both pinned crypto panels. No data on or after 2025-09-11 UTC. No input
overrides, network, orders, paid activity, selection or tuning.

- Cross Coinbase and Alpaca with costs 1×, 2×, 3× and zero or one extra
  tradable session per sleeve. Use Batch 17 opening marks, $225 each plus
  $50 idle, from 2023-03-05 through 2025-09-10. Carry ETFs over closures.
  Preserve next-open fills, entry floors, fee-inclusive caps, terminal
  liquidation and Fraction conservation. Reject dust or unfunded entries.
- Freeze the complete product of paired Donchian lengths (44/16, 55/20,
  66/24), strict population volatility ceilings (320, 400, 480 bp on 20
  daily returns), positive ETF gain lookbacks (96, 120, 144 sessions) and
  ETF population volatility windows (16, 20, 24 sessions). Keep Batch 14
  ranking and exclude SPY. Check the center against the original replays.
  Score all 81 settings. Report 80 noncenter neighbors separately from
  the center, per case and jointly across all 12 cases. Require zero
  episodes at or below $425 and at or above 15% peak drawdown and exact
  maximum drawdown below 15%. Continue diagnostic paths after breaches.
- Slide the center path one UTC day at a time. Each complete interval
  includes the starting open and the open six calendar months later,
  clamped to month end. Carry positions and cash without restarting or
  adding boundary trades. Compute return relative to the first mark,
  restart the peak there and preserve the absolute $425 floor. Count
  contiguous episodes, including a breach at the first mark. Report
  highest drawdown and lowest return separately, earliest start on ties.
- For 2022 replay the original ETF schedule from the first catalog
  session, using both Batch 14 standalone allocations ($450 plus $50
  and $225 plus $275), all costs and lags. Use 2021-12-31 as baseline
  through 2022-12-31, without forced year-end trades. Report sleeve and
  cash-inclusive metrics separately. No crypto history is backfilled.
