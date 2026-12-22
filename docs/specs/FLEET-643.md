---
ticket: FLEET-643
title: Synthetic router demotion sequence oracle
base: cfee1a85a429b2d68d2d653f0b2b48255786877c
tier3_locked: true
activation: false
---

## Scope

- `internal/router/demotion_oracle_test.go` adds `TestDemotionOracle`.
  The test uses the standard library and the repository's lifecycle
  package under test. All journals live in `t.TempDir()`.
- `internal/router/testdata/router_demotion_vectors.json` contains a
  synthetic v2 policy, seed 643, five breach cases and six gate cases.
  Its SHA-256 is `d99a702e1b5953264916ea1adc09c73796d0a1503906630c6a329c443060ef9d`.
- `docs/specs/FLEET-643.md` records coverage and verification.

No production code, real inventory, external services, credentials,
orders or network calls are involved. Modeled live origins are replay
inputs only. The oracle has no live execution target.

## What the oracle checks

1. Each of alpha decay, fast breaks in both directions, drawdown and
   slippage crosses its threshold on a completed observation. The test
   reuses the promotion bar to exclude an age grace period. It also
   supplies each shock from a modeled live origin. Both paths must
   immediately demote and return a locked, halted, shadow-only plan.
   The simulated flatten is observed through the demotion receipt key,
   exact flattened units, empty remaining sleeve and zero weight.
2. A PCG sequence shuffles five strategies over ten daily observations.
   The first two demotions force one pause and one clean two-bar cooldown.
   Random shocks, gaps, pauses and holdings vary subsequent decisions.
   A separate stage model checks each transition across journal reopens.
   For every preview, funded, empty and seeded subset ledgers exercise
   the same committed history. Residual units retain the demotion key
   across pause, shadow recovery and re-entry, even outside the recent
   receipt window. Re-promotion from zero must identify the new spell.
3. The expected equal-weight share in units of 1e-8 is the lesser of
   60,000,000 and integer division of 89,999,999 by the paper count.
   Each exact weight and the entire cash remainder must agree. Every
   route outside a fresh promotion has zero entry weight.
4. Each funded sleeve owns one to five billionths of BTC. Inventory starts
   at exactly those claims plus 207,247 billionths of reserved BTC. The
   oracle checks sibling units and reconstructs final inventory from the
   reserve and all unflattened claims using integer arithmetic. For every
   breach and both origins, reduce inventory from 0.000207248 to
   0.000207247 BTC while retaining a 0.000000001 BTC claim. This must
   fail without returning any sleeve or inventory plan.
5. Gate rows give required days, observed days, trades and expected
   promotion (0 or 1). Cases cover 7 and 14 days and the 15-trade boundary.
   To keep race runtime bounded, a synthetic daily receipt suffix for
   days 1–88 follows a real temporary day-zero commit. Lifecycle restore
   verifies the chain. Day 89 is committed and day 90 previewed. Only
   day 90 satisfies age. Both live-target attempts, with and without an
   invented grant digest, must return `TIER3_LOCKED_OWNER_GATE` and no plan.
   Reopening after a same-bar gap and a healthy retry must reduce the next
   day's age to one. No intervening 90-day market simulation is claimed.

## Local verification

Go 1.26.12, `GOMAXPROCS=2`, `GOFLAGS=-buildvcs=false`,
`GOTMPDIR=$HOME/.cache/gotmp`, `GOPROXY=off`. Heavy commands ran under
`flock /tmp/zack-gelt-heavy-tests.lock`. The gofmt output is 300 lines.

```sh
go test -p 2 -count=1 -timeout=3s -run '^TestDemotionOracle$' -v ./internal/router
go test -p 2 -race -count=1 -timeout=3s -run '^TestDemotionOracle$' -v ./internal/router
go test -p 2 -race -count=1 -v ./internal/router/... ./internal/lifecycle/... ./test/archcheck
```

The focused test passed in 0.97 s normally and 1.80 s under race.
Package times were 0.974 s and 2.814 s. Full command wall times including
build and race shutdown were 1.455 s and 3.795 s. The scoped race suite
passed in 17.747 s wall time, including 1.97 s for the oracle. Router,
lifecycle and archcheck package times were 3.008 s, 17.070 s and 2.663 s.
Architecture reported M1=0, M2=0, W=0, 17=0, L=1 and unchanged reachability
of 36/45 with nine existing islands and `new=[]`. Build, vet, new-finding
lint and govulncheck with the cached offline database passed.
