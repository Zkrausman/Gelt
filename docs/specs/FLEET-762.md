---
ticket: FLEET-762
title: Batch 30 matched sizing and ETF winner veto
base: 6d6c2b75fe2ef9be0d314b8d88ca4088bebb05b3
scope: Offline compiled Train+Val manifests
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_materialized: false
holdout_accessed: false
---

## Scope and result

- In `internal/barbell500/`, `fee_matched.go`, `monthmin_veto.go`,
  `manifest_eval.go` and their tests reuse the existing books, signals,
  exact fees, annual reconciliation and breaker. Fixed 25/25 disables
  transfers and resizing. Legacy fixed stays 15/25.
- In `cmd/gelt-qualify/`, `manifest_test.go` checks four new
  `testdata/manifests/barbell500-*.json` files for the two matched
  controls and the fixed and InvVol veto cases.
- In `research/agent_discover/`, `manifest_bridge.py`, `manifest_runner.py`,
  `test_manifest_bridge.py`, `test_digest_pipeline.py` and
  `test_manifest_runner.py` cover the 15 allowed tuples, profile pins
  and unsupported combinations.
- In `docs/research/`, [Batch 30](../research/batch30-sizing-isolation-and-veto.md),
  the [unified leaderboard](../research/barbell500-unified-trainval-leaderboard.md),
  their JSON companions and `HYPOTHESIS_LEDGER.md` record the evidence.
  Matched InvVol reduced maximum DD in 12/12 pairs and raised net in
  7/12. The veto improved fixed net in 6/6 but trailed in every fixed
  2024 and partial 2025 slice. No qualification or selection.

## Reproduction

With Go 1.26.12 under the shared test lock, run
`go test -p 2 -count=1 -v -run '^TestMonthMinScreen$' ./internal/barbell500 -args -batch30-screen`.
The pinned Batch 11 reader authenticates all three headers before bars.
The screen counted 21 vetoes on 631 daily LowVol winners before
registration. Include the last completed close in the 21-session
minimum. A veto means cash, never a replacement. Exclude terminal
liquidation. An independent Fraction count agreed by year (11, 8, 2).

Build with `GOFLAGS=-buildvcs=false go build -p 2 -o "$bin" ./cmd/gelt-qualify`.
Follow [Batch 29](FLEET-756.md) for the 11 prior manifests and private
tapes. Check [all pins](../research/batch30-sizing-isolation-and-veto.json).
Add the four new files unchanged. Run each candidate with
`-barbell-manifest "$file" -etf-tape "$macro" -crypto-tape "$venue"`.

For both venues use `manifest_runner.run_comparison(binary, manifests, macro,
{"coinbase": coinbase, "alpaca": alpaca}, timeout=180)`. Named comparisons
check each report against `manifest_bridge.cost_profile` and reject
legacy fees on either matched control. Compare the returned report
hashes and exact leaderboard values before compacting nested tier
objects and appending the calendar-year table.

All 22 previous report hashes reproduced. The 30 compiled reports
reconciled 90 full tiers with 270 continuous annual slices and zero
trips or dust. The existing synthetic manifest end-to-end suite took
3.78 s normally and 10.95 s with race instrumentation (3.21 s timed CLI).
