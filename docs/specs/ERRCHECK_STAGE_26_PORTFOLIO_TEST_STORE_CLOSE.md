---
type: Specification
title: Errcheck burn-down stage 26 portfolio test store cleanup
timestamp: 2026-12-08T00:00:00Z
status: implemented-pending-review
execution_enabled: false
---

# Errcheck burn-down stage 26 portfolio test store cleanup

## Behavior

`TestRebalancer_ConcurrentUpdates` now reports any error returned while closing
its in-memory store during cleanup. The existing concurrent update and weight
assertions are unchanged.

## Decision and scope

Pinned golangci-lint v2.15.0 on master
`72e919aff94e61d2bd1183694074210f589a1dfd` reported the ignored `Store.Close`
result in `pkg/portfolio/rebalancer_test.go`. `Store.Close` waits for queued
asynchronous writes and returns the database close error (`pkg/store/sqlite.go`),
so the test reports a cleanup failure after its worker goroutines have joined.
This follows the checked-cleanup pattern in
`ERRCHECK_STAGE_23_VERSION_PIPE_CLEANUP.md` and the checked-return-value rule
in `AGENTS.md` (2026-07-27). No portfolio, storage, runtime, provider,
credential, or trading behavior changes.

## Verification

- Focused `go test ./pkg/portfolio -run TestRebalancer_ConcurrentUpdates
  -count=1` passed.
- Full `go test ./...`, `go test -race ./...`, `go build ./...`, and
  `go vet ./...` passed on local Go 1.26.8.
- The pinned golangci-lint v2.15.0 patch check reported 0 new issues.
- Uncapped errcheck inventory dropped from 85 to 84 findings.
- Four bounded 3-second pricing/risk fuzz targets passed: Greeks invariants,
  vertical spread payoff bounds, iron condor payoff bounds, and descriptive
  portfolio risk limits.
- Local pinned govulncheck v1.10.0 on Go 1.26.8 exits 3 for 12 reachable
  standard-library advisories fixed in Go 1.26.11, plus 2 imported-package and
  40 module advisories it reports as not called. Hosted CI on Go 1.26.11 is
  authoritative.
- `go.mod` and `go.sum` are unchanged.

## Changed files

- `pkg/portfolio/rebalancer_test.go`
- `docs/specs/ERRCHECK_STAGE_26_PORTFOLIO_TEST_STORE_CLOSE.md`
