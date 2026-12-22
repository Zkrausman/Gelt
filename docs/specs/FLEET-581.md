---
ticket: FLEET-581
title: Fixed-scale performance and risk JSON
scope: Tier 1 offline serialization
activation: false
status: draft
---

# Fixed-scale performance and risk JSON

Preserve the JSON keys. Emit nine decimal places for quantity and two for
the other eleven values, including zero. Round only for JSON. Leave trade
journals, performance calculations and leaderboard percentage rendering exact.

- `pkg/shadow/shadow.go` and `shadow_test.go` cover exact performance amounts,
  legacy fractions and fixed-scale output using validated Decimal.Fixed.
- `pkg/thesis/thesis.go` and `thesis_test.go` preserve numeric input and
  self-documentation while emitting decimal strings for all four amounts.
- `pkg/server/server.go` and `shadow_test.go` cover the shadow and risk routes
  using a temporary journal and loopback telemetry fixture.
- `pkg/server/leaderboard.go` and `leaderboard_test.go` retain transfer fields,
  absent and null drawdown, explicit zero and exact ratios for rendering.

## Evidence

The landed FLEET-579 checker at `d3b0a6d` reported nine tracked #328
findings in `go test -v ./test/archcheck/...`. The patched tree reports
zero. Total W findings fell from 29 to 17, including three additional
shadow handler findings. The tests also cover the unpinned total P&L,
net P&L and ATR stop. No checker or guard changes.

The legacy dashboard JavaScript requires a coordinated parser update before
release. It rejects string shadow P&L and calls toFixed on positive risk P&L.
