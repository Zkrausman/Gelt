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
if setup starts returning an error. No live data, providers, or orders are
involved.

## Changed files

- `pkg/strategies/vwap_rebound_test.go`: fail the owning test if strategy
  initialization fails in any of its four test setup sites.
- `docs/specs/ERRCHECK_STAGE_12_VWAP_TESTS.md`: this scope and verification
  record.

## Verification

- Focused `go test ./pkg/strategies` passed on the candidate.
- Full test, race, build, vet, bounded fuzz, lint, vulnerability, and exact-
  source CI evidence will be recorded after final review.
