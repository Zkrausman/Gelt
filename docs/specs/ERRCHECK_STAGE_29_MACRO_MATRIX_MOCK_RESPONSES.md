---
type: Specification
title: Errcheck burn-down stage 29 macro matrix mock responses
timestamp: 2026-12-08T00:00:00Z
status: implemented-pending-review
execution_enabled: false
---

# Errcheck burn-down stage 29 macro matrix mock responses

## Behavior

The two local `httptest` handlers in `pkg/macro/matrix_test.go` now report
failed writes for synthetic macro responses and intentionally invalid JSON.
The call-counting and empty-matrix assertions are unchanged.

## Decision and scope

Pinned golangci-lint v2.15.0 on master
`6226cb739cd5ad76b01f2f0d3c272275f5d68531` reports two unchecked response
writes in these local tests. Checking the `io.Writer` results prevents a
failed test fixture transport from being mistaken for the intended parsed
response. Tests use only a loopback `httptest` server and synthetic JSON with
a dummy API key; no provider, credentials, or trading behavior are accessed.
This follows the checked-error rule in `AGENTS.md` (2026-07-27).

## Verification

- Focused `go test ./pkg/macro -run 'TestMacroMatrix' -count=1` passed.
- Full `go test ./...`, `go test -race ./...`, `go build ./...`, and
  `go vet ./...` passed on local Go 1.26.8.
- The pinned golangci-lint v2.15.0 patch check reported 0 new issues.
- Uncapped errcheck inventory dropped from 80 to 78 findings.
- Four bounded 3-second pricing/risk fuzz targets passed: Greeks invariants,
  vertical spread payoff bounds, iron condor payoff bounds, and descriptive
  portfolio risk limits.
- Local pinned govulncheck v1.10.0 on Go 1.26.8 exits 3 for 12 reachable
  standard-library advisories fixed in Go 1.26.11, plus 2 imported-package and
  40 module advisories it reports as not called. Hosted CI on Go 1.26.11 is
  authoritative.
- `go.mod` and `go.sum` are unchanged.

## Changed files

- `pkg/macro/matrix_test.go`
- `docs/specs/ERRCHECK_STAGE_29_MACRO_MATRIX_MOCK_RESPONSES.md`
