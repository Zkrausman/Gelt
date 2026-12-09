---
type: Specification
title: Errcheck burn-down stage 34 cache cleanup
timestamp: 2026-12-09T00:00:00Z
status: implemented-pending-review
execution_enabled: false
---

# Errcheck burn-down stage 34 cache cleanup

## Behavior

Cached query row, prepared statement, and transaction cleanup errors are now
checked and logged through `slog.Warn`. The expected `sql.ErrTxDone` from the
deferred rollback after a successful commit is recognized and suppressed.
Existing cache query results and update behavior are unchanged.

## Decision and scope

This batch closes three errcheck findings in `pkg/data/cache.go`. It also
converts the existing cache-update warning to structured logging in line with
the repository logging rule. No provider fetch, broker, order, or strategy
runner behavior was added or invoked.

## Verification

Passed:

- `go test -p 2 ./pkg/data -run '^TestCachingProvider' -count=1`
- `golangci-lint run --new-from-rev=origin/master`: 0 new findings.
- `git diff --check`

The package-only errcheck invocation also reports three existing response-body
close findings in `pkg/data/reddit.go` and `pkg/data/x_api.go`; those files are
outside this SQL cleanup batch. Exact-head hosted CI and independent review are
required before merge.

## Changed files

- `pkg/data/cache.go`
- `docs/specs/ERRCHECK_STAGE_34_CACHE_CLEANUP.md`
