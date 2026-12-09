---
type: Specification
title: Errcheck burn-down stage 39 health diagnostics
timestamp: 2026-12-09T00:00:00Z
status: implemented-pending-review
execution_enabled: false
---

# Errcheck burn-down stage 39 health diagnostics

## Behavior

Health diagnostics now report HTTP response body close failures as failed
checks. Buying-power strings are parsed strictly, and malformed, non-finite, or
wrongly typed values fail with an explicit diagnostic instead of being treated
as a numeric balance.

## Decision and scope

This batch closes two response-body cleanup findings and one unchecked
buying-power parse in `pkg/health/diagnostic.go`. The regression uses only a
local `httptest` server and synthetic account responses. No provider calls or
broker, order, or strategy-runner changes are included.

## Verification

Passed focused checks:

- `go test -p 2 ./pkg/health -count=1`
- `golangci-lint run --enable-only errcheck ./pkg/health` (0 issues)
- `git diff --check`

Exact-head hosted CI and independent review are required before merge.

## Changed files

- `pkg/health/diagnostic.go`
- `pkg/health/diagnostic_test.go`
- `docs/specs/ERRCHECK_STAGE_39_HEALTH_DIAGNOSTICS.md`
