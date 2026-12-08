---
type: Specification
title: Errcheck burn-down stage 11 regime matrix concurrency test
timestamp: 2026-12-08T00:00:00Z
status: implemented
execution_enabled: false
---

# Errcheck burn-down stage 11 regime matrix concurrency test

## Behavior

`TestReadRegimeMatrix_Concurrency` now owns its JSON fixture under `t.TempDir`,
checks initial and concurrent JSON serialization and file writes, and reports
writer failures to the test. Error paths release `MatrixMutex` before returning
from the writer goroutine. `t.TempDir` removes the fixture after the test and
its reader/writer goroutines complete. The test continues to exercise the same
shared-lock/read and exclusive-lock/write behavior; production code is
unchanged.

## Decision and scope

This test-only change resolves the four `errcheck` findings in
`pkg/macro/regime_test.go` found by golangci-lint v2.15.0 on master
`75177446b3f52397cc43a8011736036af006e47a`. It follows the pinned patch-only
lint policy in `AGENTS.md` and `Go-Static-Analysis-and-Vulnerability-Checks.md`
(2026-12-07). The preceding Stage 10 Reddit mock-test cleanup (2026-12-08)
made ignored fixture errors fail their test; this stage applies that policy to
the regime matrix's temporary file and shared lock. These dated decisions do
not change production locking behavior or the delivery gates. No providers or
external data are used.

## Changed files

- `pkg/macro/regime_test.go`: use test-owned temporary storage and report
  serialization/write failures without leaving the mutex locked.
- `docs/specs/ERRCHECK_STAGE_11_REGIME_MATRIX_TESTS.md`: this scope and
  verification record.

## Verification

- Focused `go test ./pkg/macro` and `go test -race ./pkg/macro` passed.
- `go test ./...`, `go test -race ./...`, `go build ./...`, and `go vet ./...`
  passed. All four repository bounded fuzz commands passed.
- golangci-lint v2.15.0 with `--new-from-rev=origin/master` reports 0 new
  findings. The uncapped full errcheck inventory is 132, down from 136; the
  full default lint output remains the existing capped 110 findings (50
  errcheck, 35 gosec, 25 exhaustive).
- Pinned govulncheck v1.10.0 on local Go 1.26.8 reports the known 12 reachable
  standard-library advisories fixed in Go 1.26.11, plus 2 imported-package and
  40 required-module advisories that the scanner says are not called. Exact
  master CI on Go 1.26.11 passed this gate on base `7517744`:
  <https://github.com/Zkrausman/Gelt/actions/runs/48141463410>.
- `git diff --check` passed; `go.mod` and `go.sum` are unchanged.
- Fresh initial and final independent/adversarial reviews found no blocker/high
  findings. The parent reran the required verification after final review.
  Exact-head and master CI receipts will be recorded in the delivery PR.
