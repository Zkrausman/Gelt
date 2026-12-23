---
title: "FLEET-695 — Optional crypto entry volatility cap"
status: implemented
scope: offline synthetic replay
---

## Behavior

Call `ReplayWithVolCap(etf, crypto, mode)` to apply the Batch 15 cap to the
winning crypto breakout while flat. A veto leaves the sleeve in cash.
There is no second choice. Existing holdings follow the same stop, breaker
and terminal liquidation rules. ETF selection is unchanged.

At open i the gate uses closes [i−21, i) for 20 daily simple returns
`r[j] = close[j] / close[j−1] − 1`. Exact rational arithmetic compares
`20 * sum(r²) − sum(r)² < (20 * 4/100)²`. Equality fails. Missing history,
invalid indices and invalid or nonpositive window closes fail closed.
The replay still validates the entire tape before making decisions.

## Files and invariants

- `internal/barbell500/volcap.go` adds the opt-in entry point and predicate.
- `internal/barbell500/replay.go` enables the check only on the opted-in
  crypto panel. Replay, ReplayWithMode and qualification leave it disabled.
- `internal/barbell500/volcap_test.go` covers exact boundaries, causality,
  bad inputs, selection, holds, exits and synthetic replay across fee tiers.
- `docs/specs/FLEET-695.md` records the contract and verification.

The route stays `ROUTE_SHADOW_ONLY` with `tier3_locked: true`. No network,
external market inputs, Holdout access or activation. The qualification
manifest SHA-256 remains
`f8dc7ebcc28402ba84a7468745372b15ec39246bcbeff9ec971165ea3b401069`.

## Verification

Synthetic Python Fraction vectors alternate flat and +8% returns for
exactly 4% population deviation. Changing the final close by ±0.000000000000000001
distinguishes the two sides of the cutoff. Separate single-jump vectors
accept 18% and reject 19%. All four focused Go tests passed via
`go test -p 2 ./internal/barbell500 -run VolCap`.

`go test -race -p 2 ./internal/barbell500/... ./test/archcheck/...` passed,
including unchanged parity, breaker, qualification and architecture checks.
