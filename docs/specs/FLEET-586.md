---
ticket: FLEET-586
title: Exact shadow ratios and book returns
scope: Tier 1 offline arithmetic and compatibility
activation: false
status: draft
---

# Exact shadow ratios and book returns

- `pkg/shadow/shadow.go`, `ensemble.go` and `paper_runner.go` retain exact
  P&L percentages, win rates, profit factors and drawdown. An undefined
  all-win profit factor and an uncomputed plan P&L percentage stay zero.
  Journals retain recurring quotients. Public ratios stay JSON numbers,
  with at least 20 significant digits for recurring results. USD performance
  fields retain their two-place string format.
- `pkg/server/server.go` uses the validated performance projection without
  a floating-point infinity sentinel.
- `internal/books/books_linux.go` keeps feature window validation and
  compares exact close returns against the compiled decimal thresholds.
- `pkg/shadow/shadow_test.go`, `ensemble_test.go` and `paper_runner_test.go`
  cover exact arithmetic, journal reload, numeric JSON and breaker limits.

## Evidence

At `c8583cdc84bfeec91af37c80bb92e2632d1ea461`, the architecture checker
reported 13 M1 findings. The partial change leaves one at `Decision.Close`.
The graph retains 35/47 reachable packages and 12 existing islands with
none added. No checker or diff guard changes.

The remaining conversion requires caller changes outside the assigned files.
`internal/books/metrics_linux.go` passes the close to `strconv.FormatFloat`,
`lifecycle_linux.go` compares it to a numeric literal, and
`metrics_linux_test.go` initializes it with an integer literal. All three
need decimal-compatible operations before the field can change.

`go test -exec 'env -u GOTMPDIR' -p 2 -count=1` passed for
`./pkg/shadow/...` (6.208s), `./test/shadow_e2e/...` (0.522s) and
`./internal/books/...` (0.007s). The compiler used disk storage while
temporary fixtures used `/tmp`. `go test -v -count=1 ./test/archcheck/...`
passed (0.526s) with M2 unchanged at 63 and W unchanged at 1.
