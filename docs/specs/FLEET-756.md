---
ticket: FLEET-756
title: Batch 29 bounded InvVol and calendar-year consistency
base: 4a14301d3ea9afb28680e2dd8f1fd4d927a6858e
scope: Offline Train+Val manifests
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_materialized: false
holdout_accessed: false
---

## Scope

- In `internal/barbell500/`, `invvol_120d.go` pairs the original five-session
  ETF clock with capped and uncapped 55/20 using unchanged `invRun`.
  `manifest_eval.go` adds both routes and nine `years` records per report.
  Their `_test.go` files cover cadence, filters, cross-year fills, simultaneous
  breakers, future-price perturbations and rejection of accounting drift.
- In `cmd/gelt-qualify/`, `manifest_test.go` checks CLI parity with
  `testdata/manifests/barbell500-120d-{volcap,donchian}-invvol.json`.
  In `research/agent_discover/`, `manifest_bridge.py` and
  `test_manifest_bridge.py` cover the 11-tuple allowlist.
- In `docs/research/`, `batch29-120d-invvol-manifest.{md,json}`,
  `barbell500-unified-trainval-leaderboard.{md,json}` and
  `HYPOTHESIS_LEDGER.md` record the evidence. The comparison JSON remains
  the runner's output. Annual scores appear in the Markdown summary and
  exact Batch 29 JSON. Cobalt's separate seven/nine-row reader cannot
  display the eleven-row board.

## Evidence and reproduction

Use Linux Go 1.26.12 with `GOFLAGS=-buildvcs=false` and
`go build -p 2 -o "$bin" ./cmd/gelt-qualify`. Follow the
[Batch 28 procedure](FLEET-751.md#reproduce), adding both 120d InvVol
manifests unchanged to the nine in the private candidate directory.
Require the three [pinned caches and tapes](../research/batch29-120d-invvol-manifest.json).
The Batch 11 reader checks all headers before bars, authenticates each
payload and requires every session before 2025-09-11 UTC.

The compiled `-barbell-manifest` comparison evaluated 22 reports with
three fee tiers each. All 54 previous tier scores were unchanged. Report
hashes change because every report now includes annual records.

Each tier uses a second continuous pass through the native execution
functions. Require exact agreement with the primary replay on final
equity, maximum DD, fees, sides, switches, breach dates, liquidation,
latch and dust. Group the 921 post-cost marks by UTC year, carrying
positions and opening equity. The relative annual returns must compound
to the full result. A separate Fraction calculation from 60,786 private
marks checked all 198 annual nets, local drawdowns and distinct trip
counts. No price tapes or daily paths are published.

[Batch 29](../research/batch29-120d-invvol-manifest.md) recorded lower
DD in 12/12 pairs and higher net in 8/12. No tuning or qualification.
