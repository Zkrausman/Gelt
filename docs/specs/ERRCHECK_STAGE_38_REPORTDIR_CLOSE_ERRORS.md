---
type: Specification
title: Errcheck burn-down stage 38 report directory close errors
timestamp: 2026-12-09T00:00:00Z
status: implemented-pending-review
execution_enabled: false
---

# Errcheck burn-down stage 38 report directory close errors

## Behavior

`LoadDirectory` and `readRegularFileAt` now check close errors for the selected
directory and opened report files. A close failure is joined with any prior
error and invalidates the returned bundle or file contents. Existing path,
symlink, size, and format checks remain in place.

## Decision and scope

This batch addresses the two `errcheck` findings in Linux-only
`pkg/reportdir/reportdir_linux.go`. It adds no dependencies and makes no broker,
order, provider, or strategy-runner changes.

## Verification

Passed focused checks:

- `go test -p 2 ./pkg/reportdir -count=1`
- `golangci-lint run --enable-only errcheck ./pkg/reportdir` (0 issues)
- `git diff --check`

Exact-head hosted CI and independent review are required before merge.

## Changed files

- `pkg/reportdir/reportdir_linux.go`
- `docs/specs/ERRCHECK_STAGE_38_REPORTDIR_CLOSE_ERRORS.md`
