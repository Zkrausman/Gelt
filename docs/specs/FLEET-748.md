---
ticket: FLEET-748
title: Observer build fence and compiled manifest coverage
base: 2ec5e5bef4c030c6b9fc7e2482382a9d4268bbdd
scope: Offline architecture and synthetic CLI tests
risk: routine
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_accessed: false
---

## Architecture

Default and tagged import checks found no external consumer of
`gelt/internal/observer`. The only changes to `internal/observer/control.go`
and `control_test.go` are matching `legacy_parked` build constraints. Both
tests still pass with `go test -tags=legacy_parked ./internal/observer`.

`test/archcheck/graph_test.go` raises the reachability minimum from 94%
to 96%. The eight commands reach 48/49 active packages (98.0%, rounded),
up from 48/50. Only `pkg/server/auth` remains isolated under FLEET-509.
The graph showed zero new islands, zero unclassified packages and zero
layer inversions. The debt and inversion checks remain intact.

## Compiled CLI

`test/shadow_e2e/manifest_qualify_e2e_test.go` builds `cmd/gelt-qualify`
offline and invokes `-barbell-manifest` on invented ETF and crypto tapes.
The seven routes cover weekly Donchian and VolCap, low-volatility fixed,
InvVol and SPY scaling, and Trend200 fixed and InvVol. Both sleeves
trade at every tier. All seven 1× final equities differ. All 21 results
match the corresponding direct replays exactly (equity delta 0.000000).
The test checks the locked route, cost profiles, gates, file hashes and
byte-identical stdout and published reports.

An unknown manifest field and a copied timestamp set to 1757548800 in
each tape separately must exit 2 with no stdout and preserve the previous
report. No real tapes, owner BTC, broker or Holdout inputs are involved.

The focused `go test -p 2 -run '^TestManifestQualifyE2E$' -v ./test/shadow_e2e`
took 4.16 s including build, concurrent direct controls and comparisons.
A five-second deadline now spans that focused run. A deliberately delayed
build that previously passed in 11.43 s failed at the deadline. The seven
CLI replays and three refusals took 3.383 s. Their five-second limit applies
in both builds. The race suite times its instrumented controls separately.
