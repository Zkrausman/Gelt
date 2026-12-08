---
type: Specification
title: Errcheck burn-down stage 12 VWAP strategy tests
timestamp: 2026-12-08T00:00:00Z
status: implemented
execution_enabled: false
---

# Errcheck burn-down stage 12 VWAP strategy tests

## Behavior

The four `VWAPReboundStrategy.Init` calls in `pkg/strategies/vwap_rebound_test.go`
now check and report initialization errors as fatal test setup failures. The
existing VWAP signal, bounds, insufficient-data, metadata, and trend-filter
assertions remain unchanged. Production strategy code and registration behavior
are unchanged.

## Decision and scope

The four unchecked `Init` results were found by golangci-lint v2.15.0 on master
`6c7268209d42615c51c76598fe4ce0278e493304`. This test-only cleanup follows the
pinned patch-only errcheck policy in `AGENTS.md` and
`Go-Static-Analysis-and-Vulnerability-Checks.md` (2026-12-07). The existing
`TASK_017_UnitTest_Expansion.md` records this file's original VWAP cases and
accepted signal bounds; this change preserves that intent while failing clearly
if setup starts returning an error. No live data, external providers, or
orders are involved; the tests use only local mock providers.

## Changed files

- `pkg/strategies/vwap_rebound_test.go`: fail the owning test if strategy
  initialization fails in any of its four test setup sites.
- `docs/specs/ERRCHECK_STAGE_12_VWAP_TESTS.md`: this scope and verification
  record.

## Verification

- `go test ./pkg/strategies`, `go test -race ./pkg/strategies`, `go test ./...`,
  and `go test -race ./...` passed.
- `go build ./...`, `go vet ./...`, and all four repository bounded fuzz
  commands passed.
- golangci-lint v2.15.0 with `--new-from-rev=origin/master` reports 0 new
  findings. The uncapped full errcheck inventory is 128, down from 132; full
  default lint remains at the existing capped 110 findings (50 errcheck, 35
  gosec, 25 exhaustive).
- Pinned govulncheck v1.10.0 on local Go 1.26.8 reports the known 12 reachable
  standard-library advisories fixed in Go 1.26.11, plus 2 imported-package and
  40 required-module advisories it says are not called. Exact-master Go
  1.26.11 CI on base `6c72682` passed this gate:
  <https://github.com/Zkrausman/Gelt/actions/runs/48145254264>.
- `git diff --check` passed; `go.mod` and `go.sum` are unchanged.
- Initial and final independent/adversarial reviews of candidate `d6ffdd8` found
  no blocker/high findings. This candidate adds the review-status wording
  correction requested by the final reviews; the final adversarial review of
  this candidate found no code blockers. The parent will rerun required
  verification on this candidate; exact-head and master CI receipts will be
  recorded in the delivery PR.
