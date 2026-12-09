---
type: Specification
title: Errcheck burn-down stage 41 macro resource errors
timestamp: 2026-12-09T00:00:00Z
status: implemented-pending-review
execution_enabled: false
---

# Errcheck burn-down stage 41 macro resource errors

## Behavior

FRED response body close errors and regime-matrix file close errors are joined
with earlier errors; results are cleared if cleanup fails. FRED results enter
the cache only after response cleanup succeeds. The synthetic MCP response
writer checks its return error.

## Decision and scope

This batch addresses four `errcheck` findings in `pkg/macro`. The provider
registration test now inspects registered prefixes without querying the
provider. Synthetic transports verify response-close errors are returned and
failed FRED results are not cached. Other package tests use local
`httptest` servers, synthetic fixtures, or no-key fallback; no external
provider calls are made.

## Verification

Passed focused checks:

- `go test -p 2 ./pkg/macro -count=1`
- `golangci-lint run --enable-only errcheck ./pkg/macro` (0 issues)
- `git diff --check`

Exact-head hosted CI and independent review are required before merge.

## Changed files

- `pkg/macro/macro.go`
- `pkg/macro/provider.go`
- `pkg/macro/regime.go`
- `pkg/macro/provider_test.go`
- `pkg/macro/macro_provider_test.go`
- `pkg/macro/macro_test.go`
- `docs/specs/ERRCHECK_STAGE_41_MACRO_RESOURCE_ERRORS.md`
