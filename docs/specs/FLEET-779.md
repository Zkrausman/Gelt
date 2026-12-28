---
ticket: FLEET-779
title: Capped core factor isolation, plateau and idle ETF cash
base: 37e5ac492e3e34a746d0d2a82cbf255025fa794e
scope: Tier 1 offline replay
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_accessed: false
holdout_materialized: false
---

## Acceptance

Keep the FLEET-776 control and center unchanged. Cross equity veto on/off
with the $225 InvVol ETF budget clamp on/off. Stress every combination
of 90/120/150 daily LowVol gain sessions, 150/200/250 SPY sessions and
21/28/35 BTC signed returns with both defenses active. Count neighbors
apart from the predeclared 120/200/28 center. Never select or retune.

Use 2022 UTC with ETFs only, $225 available and $275 idle, with maximum
account drawdown strictly below 12% and zero trips in each tier. For
2023-03-05 through 2025-09-10 UTC, require positive 2× net on each
venue, drawdown strictly below 15%, zero trips and zero dust on each
venue at 1×, 2× and 3×. Use a $50 reserve, enforced account breakers
and the existing per-side costs of 5 bp ETF and 25 bp crypto at 1×.

Compare the FLEET-778 pullback on/off under the same strict $225
post-trade ETF ceiling. Preserve the frozen budget-only center separately.
One ETF book permits a dip only on a flat core signal. Core takes priority.
Require cash conservation after costs and liquidation by the last open.
No order, account, service, spend, routing or manifest registry changes.

## Files

- `internal/barbell500/capped_core_ablation.go` and
  `internal/barbell500/capped_core_ablation_test.go` implement and test
  paired paths, signal windows, budget independence and shared execution.
- `cmd/gelt-qualify/main.go`, `cmd/gelt-qualify/capped_core.go` and
  `cmd/gelt-qualify/capped_core_test.go` dispatch and test the offline CLI.
- [Study](../research/batch35-capped-core-ablation-and-plateau.md),
  [exact record](../research/batch35-capped-core-ablation-and-plateau.json),
  [ledger](../research/HYPOTHESIS_LEDGER.md) and this spec preserve evidence.

## Reproduction

Follow [FLEET-776 staging](FLEET-776.md#reproduction) exactly, including
the Batch 11 header and payload checks, isolated input directories,
0700 scratch directory and 0600 single-link files. Never enumerate
the parent catalog. Use only the three pinned pre-cutoff exports.
With `work` set to that directory and `/tmp/zack-gelt-heavy-tests.lock`
held, run from the checkout root.

```sh
export GOTOOLCHAIN=go1.26.12 GOFLAGS=-buildvcs=false GOWORK=off
export GOTMPDIR="$HOME/.cache/gotmp" GOMAXPROCS=2
go build -p 2 -o "$work/gelt-qualify" ./cmd/gelt-qualify
"$work/gelt-qualify" -capped-core-ablation -etf-tape "$work/macro.json" \
  -coinbase-crypto-tape "$work/coinbase.json" \
  -alpaca-crypto-tape "$work/alpaca.json" > "$work/report.json"
sha256sum "$work/gelt-qualify" "$work/report.json"
```

A completed grid returns 0 regardless of individual screen outcomes.
Invalid input returns 2 without a partial report. The committed record adds
schema, input provenance, windows, cost and account metadata and stdout
SHA-256 including LF. Compare parsed fields with exact rational arithmetic.

## Evidence

- Linux amd64 Go 1.26.12 binary SHA-256
  `2821a87615617595f9821ec85be9502c7ee546de0e914bbc996e6bc535cc2c02`
  produced stdout SHA-256
  `78209fb2e80238b57a0b0cd7e32aebd9f73b8feb24b548143ddd57aa0c583639`.
  Its three input digests match Batch 34. Both InvVol baseline and full
  center matched the complete prior case records at all costs.
- Exact fraction checks reconciled all 297 reported tier rows, including
  repeated controls. Independent 2022 calculations matched all 99 ETF-only
  rows for equity, drawdown, fees, sides, invested and veto cash counts,
  plus both strict arms' pullback entries, fees, opens, trims and peak
  post-trade exposure. These rows reuse 36 distinct parameter/tier paths.
- All 26 neighbors passed. At 2× the veto reduced 2022 drawdown from
  15.441928% to 3.369248%. The ceiling alone could not change that
  standalone book. Adding pullbacks to the matched strict core increased
  2022 net by 0.228315 points and drawdown by 0.180206 points. Combined
  net fell on both venues at all costs. No new qualification evidence.
- Research unit tests passed for intake cards and Batch 18 (30), datalake
  (61), intake (37) and stats (24). The scientific suite passed 103 tests
  with the installed Python 3.12.14 runtime and local packages in a temporary
  environment. Linux checks and the independent review are recorded in the PR.
