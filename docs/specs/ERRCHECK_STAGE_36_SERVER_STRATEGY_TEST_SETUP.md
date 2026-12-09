---
type: Specification
title: Errcheck burn-down stage 36 server strategy test setup
timestamp: 2026-12-09T00:00:00Z
status: implemented-pending-review
execution_enabled: false
---

# Errcheck burn-down stage 36 dynamic strategy response checks

## Behavior

Dynamic-strategy tests now fail immediately if fixture insertion or response
JSON decoding fails. Dynamic-strategy API handlers also log response encoding
failures, preserving their existing HTTP status codes and payloads.

## Decision and scope

This batch closes six errcheck findings in `pkg/server/strategies_test.go` and
`pkg/server/strategies.go`. It covers deterministic SQLite fixtures, response
decoding, and three API response encodes. No strategy runner, provider, broker,
or order behavior changed.

## Verification

Passed:

- `go test -p 2 ./pkg/server -run '^TestHandle(GetDynamicStrategies|PostDynamicStrategy|DeleteDynamicStrategy)$' -count=1`
- `golangci-lint run --enable-only errcheck ./pkg/server`: 0 issues.
- `git diff --check`

Exact-head hosted CI and independent review are required before merge.

## Changed files

- `pkg/server/strategies_test.go`
- `pkg/server/strategies.go`
- `docs/specs/ERRCHECK_STAGE_36_SERVER_STRATEGY_TEST_SETUP.md`
