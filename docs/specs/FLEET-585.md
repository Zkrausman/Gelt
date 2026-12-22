---
ticket: FLEET-585
title: Checked server report decimals
scope: Tier 1 offline wire serialization
activation: false
status: draft
---

# Checked server report decimals

Keep source journals and JSON keys intact. Round only for output. The changes
under `pkg/server/` cover these paths.

- `cobalt_v2_sources.go` checks bounded fleet rows and legs, conserves exact
  allocation fractions and checks both eight-place wire conversions.
- `cobalt_strategy.go` validates selected fills, bins unrounded P&L and keeps
  the existing 18-place display precision and longer terminating decimals.
- `replay.go` and `leaderboard.go` keep source values for text and charts.
  JSON uses two places for cash amounts, nine for quantities and BTC fees,
  and eight for curve drawdown. Reject ambiguous octal fraction numerators.
- `server.go` returns a checked two-place `daily_cap` on `/api/v1/risk`.
- `wire_hardening_test.go` covers the route, missing and explicit zero
  amounts, malformed inputs, large integers, negative ratios and exact bins.

## Evidence

At `fc20f27`, `go test -v ./test/archcheck/...` reported 17 Rule W findings.
The patched tree reports **1**, with **0 monetary findings**. The remaining
`benchmarkChart.Equity` is the SVG polyline coordinate list produced by
`plotBenchmark` (for example `0,6 600,82`). The parent excludes the chart
from JSON. Reachability stayed at 35/47 with 12 existing islands and zero
new islands. The checker and diff guard are unchanged.

The server and shadow end-to-end tests pass. Synthetic Cobalt home, state,
strategy, replay and terminal responses match the base after normalizing
nonces, including fixtures with `50/3` and `-50/3`.

## Legacy themes

Replaying the handler response through `fetchRisk` reproduced a stale cap
and stale positions when the client called `toFixed` on the new string.
`web/static/app.js` now uses the existing validated display formatter.
`node --test pkg/server/wire_contracts_test.js` checks exact decimal text,
finite legacy numbers and position updates even when a missing, null,
fractional or malformed cap displays as `--`.
