---
title: "FLEET-699 — Synthetic fault tests for capped barbell replay"
status: implemented
scope: offline tests only
---

## Coverage

`test/chaos_soak/barbell500_volcap_chaos_test.go` uses the existing synthetic
calendar fixture with fresh flat prices. It calls both `ReplayWithMode`
and `ReplayWithVolCap` in Audit and EnforceBreaker across all three fee
tiers. Successful runs must retain the synthetic source, Tier 3 lock,
shadow-only route and zero dust.

- A quiet BTC breakout precedes a crash and a 120% rebound. Exact
  fee-adjusted proceeds verify the exit at 90. Only the default replay
  takes the volatile second entry. Fresh tape copies and a second default
  replay check for input mutation and state leakage.
- Alternating flat and +8% returns yield exactly 4% population deviation.
  The cap refuses that entry without fees. Lowering the final close by
  0.000000000000000001 restores the default trade.
- A missing session with matching rows removed, a repeated timestamp,
  zero, negative, NaN and exponent-form closes must each return an error
  and an empty result. Staleness here means a duplicate daily timestamp.
- A separate crash while holding BTC trips both limits. Enforcement must
  flatten on the next open and refuse a later quiet ETH entry despite
  recovery. Audit permits that entry.

Only the new test and this report (`docs/specs/FLEET-699.md`) change.
No production edits, external inputs, Holdout access or network calls
are needed by the tests.

## Verification

`go test -p 2 ./test/chaos_soak -run VolCap699 -v` passed all four top-level
tests and eight subtests. The base was master commit
`0950d2e10e35af800ffe1466e393430204694307`, verified green in CI run 51472848696.

`go test -race -p 2 ./test/chaos_soak/... ./test/archcheck/...` passed.
Go 1.26.12 full standard and race suites passed under the shared lock.
A local -exec wrapper aligned TMPDIR with GOTMPDIR for the ai, aistage1
and shadow child fixtures. No packages or assertions were skipped.
Vet, build, new-issue lint, text-mode govulncheck and diff checks passed.
