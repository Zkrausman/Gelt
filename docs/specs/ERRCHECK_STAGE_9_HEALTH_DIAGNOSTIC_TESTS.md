---
type: implementation specification
title: Errcheck Stage 9 — Health Diagnostic Mock HTTP Tests
date: 2026-12-08
status: implemented
---

# Errcheck Stage 9 — Health Diagnostic Mock HTTP Tests

## Purpose

Make request decoding and response serialization failures explicit in the
local HTTP fixtures for `pkg/health/diagnostic_test.go`.

## Scope and constraints

- Test-only change; no account client, diagnostic behavior, production HTTP
  paths, dependencies, or credentials changed.
- Invalid mock requests fail the test and return HTTP 400. Fixture response
  marshal failures fail the test and return HTTP 500. Response encode failures
  are reported to the test.
- Preserve the existing success and low-buying-power assertions and synthetic
  account aliases.

## Decisions and source context

- `docs/specs/Public-Snapshot-Privacy-Baseline.md`, updated 2026-10-12, states
  that health tests use synthetic account aliases with a local HTTP test server.
  This patch preserves that boundary and makes no claim about live Robinhood
  behavior.
- The existing `TASK_013_PreMarket_Diagnostics.md` documents the diagnostic
  test purpose, while the current privacy baseline clarifies the synthetic/local
  fixture provenance. No product decision or account workflow is changed.
- The checked errors follow the repository errcheck policy in
  `docs/specs/Go-Static-Analysis-and-Vulnerability-Checks.md`.

## Changed files

- `pkg/health/diagnostic_test.go`
- `docs/specs/ERRCHECK_STAGE_9_HEALTH_DIAGNOSTIC_TESTS.md`

## Verification evidence

On implementation branch `codex/lint-next-json-tests`, based on
`origin/master` at `33eba242e01e47317a33dc04318d900cb2dc60c4`:

- `go test ./pkg/health` — passed.
- `go test ./...` — passed.
- `go test -race ./...` — passed.
- `go build ./...` — passed.
- `go vet ./...` — passed.
- `golangci-lint run --new-from-rev=origin/master` — passed, 0 new findings.
- Full uncapped errcheck-only scan with golangci-lint v2.15.0 — 140 findings,
  down from 144 at base (4 fewer). No findings remain in
  `pkg/health/diagnostic_test.go`.
- Full default `golangci-lint run` — exits 1 on the existing capped 110
  findings (50 errcheck, 25 exhaustive, 35 gosec).
- Local govulncheck v1.10.0 on Go 1.26.8 exits 3 with reachable standard-library
  findings fixed in Go 1.26.11; exact Go 1.26.11 CI remains authoritative.
- `git diff --check` — passed.
- Independent/adversarial review and hosted exact-head/exact-master CI are
  required closeout gates and must be recorded in the delivery PR.

## Evidence gaps and supersession

These tests exercise local HTTP fixtures and synthetic account values. They do
not establish real account state, connectivity, or buying power. The patch adds
no credentials, provider calls, or production telemetry.
