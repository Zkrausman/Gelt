---
ticket: FLEET-588
title: Exact global and intraday drawdown decisions
scope: Tier 1 synthetic regression
activation: false
status: draft
---

# Exact drawdown decisions

- `pkg/risk/circuit_breaker.go` preserves the float API and high-water
  observations. After finite checks, `money.Ratio` takes the shortest
  round-trip decimal of each input. The shared comparison uses fractional
  cents and a signed loss fraction. Loss must strictly exceed peak times
  the fraction. A new high or nonpositive peak means zero drawdown.
- `pkg/risk/drawdown_breaker.go` alone takes the absolute limit. Negative
  equity on update or reset still trips and demotes. Nonfinite inputs fail
  closed and recovery alone cannot clear either latch.
- `pkg/risk/circuit_breaker_test.go` and `pkg/risk/drawdown_breaker_test.go`
  reproduce both original false trips at 20 to 19.7 with a 1.5% limit.
  The exact tie now passes and the next representable equity below trips.
  Tests also cover signed limits, demotion, recovery and reset.

## Offline evidence

At pinned #389 (`46850c302778ec75a049839a1fb343caf18dd53b`),
`go test -p 2 -count=1 -v ./test/archcheck/...` reported 61 M2 findings.
The patch reports 52. Comparing individual findings removes three in
CheckDrawdown, five in UpdateEquity and one in Reset with no additions.
Reachability remains 35/47 with 12 existing islands and zero new ones.
The checker is unchanged.

`go test -p 2 -count=1 ./pkg/risk/... ./test/shadow_e2e/...` passed.
