---
type: Specification
title: Errcheck burn-down stage 22 degraded presentation fixture
timestamp: 2026-12-08T00:00:00Z
status: implemented
execution_enabled: false
---

# Errcheck burn-down stage 22 degraded presentation fixture

## Behavior

`TestDegradedTelemetryPresentation` now fails immediately if it cannot create
the temporary `.gelt` directory or write its mock MCP configuration. The
fixture directory and config file use owner-only permissions. Existing
degraded-mode output assertions are unchanged.

## Decision and scope

Pinned golangci-lint v2.15.0 on master
`30f599582c5e2099debc9c35e1e8a1533f1a504d` found unchecked
`os.MkdirAll` and `os.WriteFile` results in `cmd/gelt/presentation_test.go`.
This follows the patch-only errcheck policy in `AGENTS.md` (2026-07-27).
`M21-Backtest-Portfolio-Risk-Read-View.md` and
`Educational-Fictional-Black-Scholes-Demo.md` document this test's synthetic
fallback/degraded-presentation acceptance; this patch preserves those
assertions. Stage 17's `ERRCHECK_STAGE_17_PROMOTION_TESTS.md` records owner-only
temporary fixture permissions for test data. The endpoint is an `httptest`
server returning HTTP 500, and the token is a fake string. No provider,
credential, telemetry production path, or trading behavior is added or
changed.

## Changed files

- `cmd/gelt/presentation_test.go`: check fixture directory and file creation;
  use modes 0700 and 0600.
- `docs/specs/ERRCHECK_STAGE_22_PRESENTATION_FIXTURE.md`: scope and delivery
  evidence.

## Verification

On candidate `63396b5` with Go 1.26.8, focused `go test ./cmd/gelt`,
`go test ./...`, `go test -race ./...`, `go build ./...`, and `go vet ./...`
passed. The four bounded pricing/risk fuzz targets
(`FuzzCalculateGreeksInvariants`, `FuzzVerticalSpreadPayoffBounds`,
`FuzzIronCondorPayoffBounds`, and `FuzzPortfolioRiskDescriptiveLimits`) each
passed with a 3-second bound. Pinned golangci-lint v2.15.0 patch-only lint
reports 0 issues. The uncapped errcheck inventory
(`--max-issues-per-linter=0 --max-same-issues=0`) drops from 92 findings on the
exact base to 90 on the candidate. `git diff --check` passes.

Pinned govulncheck v1.10.0 on Go 1.26.8 exits 3 with 12 reachable standard
library advisories fixed in Go 1.26.11, plus 2 imported-package and 40 module
advisories reported as not called. CI uses Go 1.26.11 and remains authoritative
for the exact source. No dependencies, hooks, lint configuration, `go.mod`,
or `go.sum` change. Exact-source CI and fresh final reviews remain delivery
gates.

## Evidence gaps

No unresolved correctness evidence gap is known. Local Go is 1.26.8 while CI
pins Go 1.26.11; hosted exact-source CI remains authoritative for
govulncheck.
