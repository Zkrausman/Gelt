---
ticket: FLEET-773
title: Batch 33 conjunction plateau
base: 2e1fc17b12cbab01dec9c84a782df988470115c3
scope: Offline Train+Val sensitivity analysis
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_materialized: false
holdout_accessed: false
---

## Frozen question

How sensitive is the registered Batch 32
[`barbell500-120d-signedvar-volcap-invvol`](../../cmd/gelt-qualify/testdata/manifests/barbell500-120d-signedvar-volcap-invvol.json)
account to changes in one or more of its three windows? Keep the center
at 28 BTC returns, 120 ETF sessions and 20 InvVol returns. Evaluate the
Cartesian product of 21/28/35, 90/120/150 and 15/20/30. Keep five-session
ETF cadence, both crypto filters, execution timing, sizing, fees,
breakers, reserve and liquidation policy fixed. No parameter selection.

## Changed files

- `internal/barbell500/plateau_conjunction.go` uses the existing signed
  gate, ETF plan, VolCap entry test, InvVol control and continuous account
  path. The same two-venue scoring and 26-neighbor summary as Batch 32
  apply. The worst full-window drawdown includes all 162 paths.
- `cmd/gelt-qualify/main.go` and `cmd/gelt-qualify/plateau.go` dispatch
  `-plateau-conjunction` with the three required tape flags. Only the
  pinned source/hash combinations or a wholly synthetic set can run.
  Exit 0 indicates a complete grid. Invalid arguments or inputs exit 2.
- `internal/barbell500/plateau_conjunction_test.go` and
  `cmd/gelt-qualify/plateau_test.go` exercise both gates, center parity,
  one-venue risk failures, simultaneous trips, annual continuity,
  calendar boundaries, input identity and the 27 unique tuples.
- The [report](../research/batch33-conjunction-plateau.md),
  [exact JSON](../research/batch33-conjunction-plateau.json) and
  [ledger](../research/HYPOTHESIS_LEDGER.md) record the evidence.

## Reproduction

Follow the [Batch 32 procedure](FLEET-769.md#reproduction) using only
`trainval-macro-etf-6-1d`, `trainval-coinbase-1d-pre20250911` and
`trainval-alpaca-1d-pre20250911`. Verify the three pinned header hashes
before calling Batch 11 `inputs()`. Verify each payload and common session
sequence, with every timestamp strictly before 2025-09-11 UTC. Use
`research.factory.ledger.encode` on the locked tapes with sources
`macro`, `coinbase` and `alpaca`, retaining the original open/close strings.
Require all three tape hashes to equal Batch 32. Never enumerate a parent
catalog or touch overlapping archives.

From the checkout root, use private scratch `work` containing those three
tapes named `etf.json`, `coinbase.json` and `alpaca.json`. Hold the shared
heavy-test lock throughout compilation and replay.

```bash
set -eu
umask 077
export GOFLAGS=-buildvcs=false GOTMPDIR="$HOME/.cache/gotmp"
export GOTOOLCHAIN=go1.26.12 GOPROXY=off GOWORK=off GOMAXPROCS=2
go build -p 2 -o "$work/gelt-qualify" ./cmd/gelt-qualify
m=cmd/gelt-qualify/testdata/manifests/barbell500-120d-signedvar-volcap-invvol.json
for v in coinbase alpaca; do
  "$work/gelt-qualify" -barbell-manifest "$m" -etf-tape "$work/etf.json" \
    -crypto-tape "$work/$v.json" > "$work/center-$v.json"
done
"$work/gelt-qualify" -plateau-conjunction -etf-tape "$work/etf.json" \
  -coinbase-crypto-tape "$work/coinbase.json" \
  -alpaca-crypto-tape "$work/alpaca.json" > "$work/grid.json"
sha256sum "$work/gelt-qualify" "$work"/center-*.json "$work/grid.json"
```

## Verification

The Linux amd64 executable SHA-256 was
`b0c67180398dc28dc167f64e4e56f0fd8cb9812f9fac93b4382bd88504286ade`.
Both center stdout hashes including LF matched the two Batch 32
`report_sha256` values. Compare each center run and its three annual
slices with these fresh manifest outputs before accepting the grid.

Use exact fractions to check each opening and closing balance, compound
the three annual returns from $500, and count the union of hard-floor and
peak breach dates. Recompute both pass rates, dispersion and worst
drawdown before rounding any display cells. The stored grid follows the
Batch 32 convention of one triple per window in `window_order`. Its
columns give net return, maximum drawdown and breaker trips. Full and
annual closing balances can be reconstructed from $500 and the returns.

## Observed results

- Compiled grid stdout including LF had SHA-256
  `3ba0f433d3b8d3b2ca1add9f47139625fc443b920f1cf09321e467a234bd4dc5`.
  The compact exact record had SHA-256
  `51f29d6148a3416df5b27e9b3cdfe727852648a76e026095218b11a34bd72f14`.
- All six center paths and 18 annual center slices matched the locked
  manifest. Independent fraction checks reconciled 162 final equities
  and 486 annual slices. Both screens passed 26/26 neighbors. Worst
  drawdown was 9.438543%, with zero trips and zero dust.
- At 2× fees Coinbase and Alpaca center net returns were 111.501034%
  and 112.146696%. Median absolute distances were 9.781287 and
  10.143611 percentage points respectively. The registered center remains fixed.
- Synthetic Go tests exercise the CLI and account contracts with
  `go test -p 2 -run '^TestConjunction' ./internal/barbell500 ./cmd/gelt-qualify`.
  The ledger checks use `python3 -B -m unittest research.agent_discover.test_intake_cards research.campaigns.test_batch18_volcap_lowvol_plateau_trainval -v`.
