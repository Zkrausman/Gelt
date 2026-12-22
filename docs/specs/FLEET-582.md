---
ticket: FLEET-582
title: Wave 4 offline shadow replay reports
scope: Tier 1 synthetic fixtures
activation: false
status: draft
---

# Wave 4 offline shadow replay reports

`cmd/gelt-shadow-fleet/main.go` retains the Cobalt view for `-spine`.
Add `-spine-summary` for deterministic JSON on stdout. Both require a
fresh replay directory and the existing paired BTC/ETH inputs.

- `internal/wiring/ledger.go` and `replay.go` retain exact per-strategy
  fills and separate rounding dust. Only a completed replay with verified
  SQLite books can publish a report. Recurring storage values still fail.
- `internal/wiring/summary.go` replays FIFO lots at each final close.
  Accounting position and fees must equal the book. Accounting PnL must
  equal equity minus initial cash plus cumulative buy and sale dust.
  The synthetic drift example assumes 45% per asset, a 1% band and gross
  benefit, 25 bp fees and 5 bp slippage. Decisions never become fills.
  Only the governor adds the protected BTC floor.
- The same file renders OpenMetrics in process and stages three private
  files in `spine/reports/`. The reportdir bundle `report-bundle.json`
  contains only `shadow-status.json`. An explicit scratch slog backend
  writes wall-clock events to `telemetry.jsonl`, outside stable hashes.
- `cmd/gelt-shadow-fleet/main_test.go`, `internal/wiring/summary_test.go`
  and `test/shadow_e2e/{replay,summary}_test.go` check the CLI, isolated
  legacy telemetry sentinel, sub-display mismatches, round trips, exact
  artifact bytes and failed replay refusal.

## Evidence

Architecture checks against `a74835a` moved from 29/47 (61.7%) to
35/47 (74.5%), with 18 to 12 islands and zero new ones. The five direct
integrations also reach `pkg/thesis`. No root or policy changes.

Two Linux runs of the built command with `-spine -spine-summary`,
`test/shadow_e2e/testdata/{bars.json,manifests}` and separate temporary
state under `/tmp` took 0.08 s and 0.11 s. Peak RSS was 20,092 and
20,112 KiB respectively (`/usr/bin/time`, Go 1.26.12, GOMAXPROCS=2).
These are local fixture observations only. Owner review required before merge.
