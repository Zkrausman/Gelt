---
type: Specification
title: Errcheck burn-down stage 28 X API mock responses
timestamp: 2026-12-08T00:00:00Z
status: implemented-pending-review
execution_enabled: false
---

# Errcheck burn-down stage 28 X API mock responses

## Behavior

The three local `httptest` handlers in `pkg/data/x_api_test.go` now report
write errors for successful, intentionally invalid JSON, and polling mock
responses. The request paths, fixed test token, fabricated payloads, and
production client behavior are unchanged.

## Decision and scope

Pinned golangci-lint v2.15.0 on master
`b6ee4f1f06a209f3117882b4b745814533aafd3c` reported three unchecked response
writes in these local tests. Checking each write ensures a failed fixture
transport is visible rather than obscuring the behavior under test. Tests use
only a loopback `httptest` server and synthetic payloads; they do not call an
external provider or read credentials. This follows the checked-error rule in
`AGENTS.md` (2026-07-27).

## Verification

- Focused `go test ./pkg/data -run 'TestXClient_SearchRecent|TestXEngine_StartPolling'
  -count=1` passed.
- Full `go test ./...`, `go test -race ./...`, `go build ./...`, and
  `go vet ./...` passed on local Go 1.26.8.
- The pinned golangci-lint v2.15.0 patch check reported 0 new issues.
- Uncapped errcheck inventory dropped from 83 to 80 findings.
- Four bounded 3-second pricing/risk fuzz targets passed: Greeks invariants,
  vertical spread payoff bounds, iron condor payoff bounds, and descriptive
  portfolio risk limits.
- Local pinned govulncheck v1.10.0 on Go 1.26.8 exits 3 for 12 reachable
  standard-library advisories fixed in Go 1.26.11, plus 2 imported-package and
  40 module advisories it reports as not called. Hosted CI on Go 1.26.11 is
  authoritative.
- `go.mod` and `go.sum` are unchanged.

## Changed files

- `pkg/data/x_api_test.go`
- `docs/specs/ERRCHECK_STAGE_28_X_API_MOCK_RESPONSES.md`
