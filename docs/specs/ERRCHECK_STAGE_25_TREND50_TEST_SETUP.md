---
title: Errcheck stage 25 Trend50 test setup
status: implemented-pending-review
created: 2026-12-08
---

# Errcheck stage 25: Trend50 test setup

## Scope

The three `TrendConfluenceStrategy.Init(nil)` calls in
`pkg/backtest/causal_trend50_comparison_test.go` now check and report returned
errors before constructing the strategy engine or asserting replay behavior.
The test fixtures and comparison behavior are unchanged.

## Rationale and constraints

The uncapped pinned errcheck inventory at master `f5ff6838669620f809f1dafa9cc22070110a53b4`
reported these three ignored initialization results. The Trend50 comparison
specification describes construction of a fresh default strategy, while the
strategy `Init` contract returns an error; checking setup keeps failures
localized and avoids silently testing an uninitialized strategy. No runtime,
provider, credential, order, or trading behavior changes.

## Verification

- Focused `go test ./pkg/backtest` passed.
- Full `go test ./...`, `go test -race ./...`, `go build ./...`, and
  `go vet ./...` passed on local Go 1.26.8.
- The pinned golangci-lint v2.15.0 patch check reported 0 new issues.
- Uncapped errcheck inventory dropped from 88 to 85 findings.
- Four bounded 3-second fuzz targets passed: Greeks invariants, vertical spread
  payoff bounds, iron condor payoff bounds, and descriptive portfolio risk
  limits.
- Local pinned govulncheck v1.10.0 on Go 1.26.8 exits 3 for 12 reachable
  standard-library advisories fixed in Go 1.26.11, plus 2 imported-package and
  40 module advisories it reports as not called. Hosted CI on Go 1.26.11 is
  authoritative.
- `go.mod` and `go.sum` are unchanged.

## Changed files

- `pkg/backtest/causal_trend50_comparison_test.go`
- `docs/specs/ERRCHECK_STAGE_25_TREND50_TEST_SETUP.md`
