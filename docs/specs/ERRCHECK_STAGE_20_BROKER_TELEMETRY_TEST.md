---
type: Specification
title: Errcheck burn-down stage 20 broker telemetry mock
timestamp: 2026-12-08T00:00:00Z
status: implemented
execution_enabled: false
---

# Errcheck burn-down stage 20 broker telemetry mock

## Behavior

The local HTTP mock in `TestGetAccountTelemetry` now reports a JSON response
encoding error through the owning test. The fixture, synthetic telemetry
payload, existing assertions, and production behavior are unchanged.

## Decision and scope

The pinned golangci-lint v2.15.0 uncapped errcheck scan at master
`4e435c184597ab594ca20921da88edeadf2a37d8` found one unchecked encoder result
in `pkg/broker/telemetry_test.go`. This follows the patch-only errcheck policy
in `AGENTS.md` (2026-07-27) and existing mock-server test coverage described
by `ERRCHECK_STAGE_6_TELEMETRY_TESTS.md` (2026-12-08). No product decision is
changed or superseded. The mock remains `httptest`-local; no broker endpoint,
credentials, external provider, or telemetry production path is introduced.

## Changed files

- `pkg/broker/telemetry_test.go`: report JSON encoder errors from the mock.
- `docs/specs/ERRCHECK_STAGE_20_BROKER_TELEMETRY_TEST.md`: scope and delivery
  evidence.

## Verification

Verification ran on implementation candidate
`ac6b1f10431c31130a25d2e2e7024cf42259b49a`; final report-only commit is
`1a87eee8a1ce560c6cf3e3590e47cf81b49a7026`. Focused
`go test ./pkg/broker`, `go test ./...`, `go test -race ./...`, `go build ./...`,
and `go vet ./...` passed on Go 1.26.8. The four bounded pricing/risk fuzz
targets (`FuzzCalculateGreeksInvariants`, `FuzzVerticalSpreadPayoffBounds`,
`FuzzIronCondorPayoffBounds`, and `FuzzPortfolioRiskDescriptiveLimits`) each
passed with a 3-second bound. Pinned golangci-lint v2.15.0 patch-only lint
reports 0 issues, and `git diff --check` passes. A full uncapped errcheck scan
(`--max-issues-per-linter=0 --max-same-issues=0`) reports 94 findings on the
exact base and 93 on the candidate, removing the finding in
`telemetry_test.go`.

Pinned govulncheck v1.10.0 on Go 1.26.8 exits 3 with 12 reachable standard
library advisories fixed in Go 1.26.11, plus 2 imported-package and 40 module
advisories reported as not called. CI uses Go 1.26.11 and remains authoritative
for the exact source. Independent and adversarial reviews of the implementation
and closeout report found no blocker/high findings. Exact-head and
exact-master CI remain delivery gates. `go.mod` and `go.sum` are unchanged; no
lint configuration, hooks, or credentials changed.

## Evidence gaps

No unresolved correctness evidence gap is known. Local govulncheck may report
toolchain findings because the installed Go version is 1.26.8 while CI pins
Go 1.26.11; hosted exact-source CI is required for the authoritative result.
