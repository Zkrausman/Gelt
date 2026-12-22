---
ticket: FLEET-622
title: Offline BRK150 close and sampling tests
scope: Tier 1 synthetic unit tests
activation: false
status: draft
---

# BRK150 unit tests

Five new top-level tests and 24 named subtests use invented decimal strings,
fixed UTC times and in-memory observations. They call only the close and
sampling functions. No observer, service, account or Paper state is needed.

- `internal/brk150/close_test.go` adds three tests. A maximum requires
  exactly 150 positive closes and retains the first spelling of a tied
  high. Repeated calls preserve the input. Invalid closes reject the
  entire window and yield NO_DECISION in either comparison position.
  Equality yields CASH. An increase of 0.000000000000000001 above 10
  yields LONG. The tests include the 48-character and two-digit exponent
  limits.
- `internal/brk150/sampling/sampling_test.go` adds two tests. The current
  five-minute slot stays eligible through 90 seconds. A sample is due
  at 30 seconds if idle. The 24 validation cases repeat each observation
  and check the read and age limits, error priority, chronology, pair,
  page and price constraints. An earlier gap in observations is allowed.
  A bar older than the preceding slot is stale, an empty window is
  missing, and duplicate bars or receipts are invalid.
- `docs/specs/brk150-unit-tests.md` records the scope and results.
  Production and inventory files are unchanged.

## Verification

Go 1.26.12 on Linux at base `dd4c571` passed all three checks.

- `go test -p 2 -count=1 -cover -v ./internal/brk150 ./internal/brk150/sampling` ran five tests and 24 subtests with 100% statement coverage in each target package.
- `go test -p 2 -race -count=1 ./internal/brk150/...` passed for the close, inventory and sampling packages.
- `go test -p 2 -v -count=1 ./test/archcheck/...` reported M1=0, W=0, 17=0 and zero new islands. M2=5 and L=1 remain.
