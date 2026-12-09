---
type: specification
title: TASK_027: Global Drawdown Circuit Breaker
status: implemented
timestamp: 2026-12-07T00:00:00Z
---

# TASK_027: Global Drawdown Circuit Breaker

## Objective
Implement a Global Drawdown Circuit Breaker that monitors the live trading engine's peak-to-trough equity curve and automatically halts all new entry signals if a critical threshold is breached.

## Implementation Details

1. **`pkg/risk/circuit_breaker.go`**:
   - Created the `EquityCurveMonitor` struct to track the high-water mark (HWM) and monitor drawdown.
   - Implemented `CheckDrawdown(currentEquity, maxDrawdownPercent)` to evaluate the current drawdown percentage against the threshold. If breached, the global `haltState` is triggered.
   - Exposed a singleton `GlobalBreaker` to be accessed by the trading engine orchestration.
   - Added `IsHalted()` to safely check the current circuit breaker state.
   - Added `ResetHalt(newInitialEquity)` to manually reset the state.

2. **Integration (`pkg/plans/registry.go`)**:
   - Updated the `EvaluateActive` function in the Trading Plan Registry to check the state of `risk.GlobalBreaker.IsHalted()`.
   - If the system is halted and the evaluated composite signal evaluates to `strategies.SignalBuy`, the request is intercepted and downgraded to `strategies.SignalHold`.
   - Appended a rejection notice to the evaluation rationale to surface the blockage for monitoring tools.
   - `SignalSell` requests remain unaffected, allowing positions to liquidate.

3. **Testing**:
   - Added `pkg/risk/circuit_breaker_test.go` to validate HWM updates and accurate threshold triggering/halting.
   - Updated `pkg/plans/plans_test.go` to simulate a global halt constraint and verify that a generated `SignalBuy` is successfully suppressed.
   - Evaluated `go test -race ./...` with a 100% pass rate.

## Result
A robust circuit breaker is integrated into the core `TradingPlan` execution pipeline, providing automated safety guardrails against out-of-control drawdown events.

## Round 1 audit follow-up

`EquityCurveMonitor` now starts halted when initial equity is non-finite. Its
drawdown check latches the halt when current equity, the configured threshold,
or the stored high-water mark is non-finite, before arithmetic or high-water
mark updates. `ResetHalt` clears the halt only when the supplied reset equity is
finite. Existing finite-input arithmetic and strict threshold comparison are
unchanged; signal routing is unchanged.

### Changed files

- `pkg/risk/circuit_breaker.go`
- `pkg/risk/circuit_breaker_test.go`
- `docs/specs/TASK_027_Global_Drawdown_Breaker.md`

### Verification evidence

| Command | Result |
| --- | --- |
| `GOCACHE=/tmp/gelt-risk-audit-gocache GOFLAGS=-buildvcs=false GOTOOLCHAIN=go1.26.1 go test -race ./... -count=1` | PASS |
| `GOCACHE=/tmp/gelt-risk-audit-gocache GOFLAGS=-buildvcs=false GOTOOLCHAIN=go1.26.1 go build ./...` | PASS |
| `GOCACHE=/tmp/gelt-risk-audit-gocache GOFLAGS=-buildvcs=false GOTOOLCHAIN=go1.26.1 go vet ./...` | PASS |
| `git diff --check` | PASS |

Go VCS stamping was disabled for local checks because the worktree's automatic
VCS status probe runs from `/home/zack`; source compilation and repository tests
still ran on this checkout. Independent functional and adversarial reviews of
the code remediation delta reported no blocker or high findings. Final review
covers this specification update and the complete changed-file diff.

## Offline source-audit follow-up

`IntradayDrawdownMonitor` now trips before drawdown arithmetic when current or
peak equity or the configured threshold is non-finite, and also trips for
negative equity (including a negative balance from a zero high-water mark).
Invalid reset equity cannot clear the guard. A nil or typed-nil plan demoter is
logged without panicking; the monitor remains tripped.

Changed files: `pkg/risk/drawdown_breaker.go` and
`pkg/risk/drawdown_breaker_test.go`.

Regression coverage reproduced the non-finite fail-open and nil-demoter panic
before the fix. Post-fix verification: `go test -p 1 ./pkg/risk -count=1`
passed, and `git diff --check` passed. Race, full-repository and hosted checks
remain unrun in this bounded pass.
