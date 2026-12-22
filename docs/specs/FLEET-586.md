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
  Decision closes use exact decimals. Their JSON preserves zero omission
  and the former exponent cutoffs for byte-checked journal snapshots.
- `internal/books/lifecycle_linux.go` checks freshness using positive closes.
  `metrics_linux.go` matches fills against the exact close.
  `metrics_linux_test.go` checks the strict 2% boundary, late samples,
  canonical snapshot bytes and slippage just above 50 basis points.
- `pkg/shadow/shadow_test.go`, `ensemble_test.go` and `paper_runner_test.go`
  cover exact arithmetic, journal reload, numeric JSON and breaker limits.

## Evidence

At `c8583cdc84bfeec91af37c80bb92e2632d1ea461`, the architecture checker
reported 13 M1 findings. The patched tree reports **0**. The graph retains
35/47 reachable packages and 12 existing islands with none added. No
checker or diff guard changes.

`go test -exec 'env -u GOTMPDIR' -p 2 -count=1` passed for
`./pkg/shadow/...` (6.185s), `./test/shadow_e2e/...` (0.484s) and
`./internal/books/...` (0.009s). The compiler used disk storage while
temporary fixtures used `/tmp`. `go test -v -count=1 ./test/archcheck/...`
passed (0.488s). M2 fell from 63 to 61 as slippage now takes the exact
close directly. W stayed at 1.
