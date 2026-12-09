---
type: Specification
title: Errcheck burn-down stage 33 feature response writes
timestamp: 2026-12-09T00:00:00Z
status: implemented-pending-review
execution_enabled: false
---

# Errcheck burn-down stage 33 feature response writes

## Behavior

Feature-list and feature-query JSON encoding failures are logged with
`slog.Warn`. Existing HTTP status codes, response payloads, and query behavior
are preserved.

## Decision and scope

This batch closes three errcheck findings in `pkg/server/server.go`. The
handlers cannot recover a response after a failed write, so they record the
encoding failure in structured logs. No provider or broker operation was
added, and feature lookup behavior is unchanged.

## Verification

Passed:

- `go test -p 2 ./pkg/server -run '^(TestFeaturesEndpoint|TestFeatureQueryExplicitAndDegraded)$' -count=1`
- `golangci-lint run --new-from-rev=origin/master`: 0 new findings.
- `git diff --check`

Exact-head hosted CI and independent reviews are required before merge.

## Changed files

- `pkg/server/server.go`
- `docs/specs/ERRCHECK_STAGE_33_FEATURE_RESPONSE_WRITES.md`
