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

Focused `go test ./pkg/broker` passed. Pinned golangci-lint v2.15.0 patch-only
lint reports 0 issues, and `git diff --check` passes. A full uncapped errcheck
scan (`--max-issues-per-linter=0 --max-same-issues=0`) reports 94 findings on
the exact base and 93 on the candidate, removing the finding in
`telemetry_test.go`. No dependencies, lint configuration, hooks, or
credentials are changed. Full verification, fresh final reviews, and hosted
exact-head/master CI remain delivery gates.

## Evidence gaps

No unresolved correctness evidence gap is known. Local govulncheck may report
toolchain findings because the installed Go version is 1.26.8 while CI pins
Go 1.26.11; hosted exact-source CI is required for the authoritative result.
