---
title: "FLEET-693 — Watched vertical spread exits"
tier: 1
evidence: synthetic
---

## Goal

Allow `ReplaySnapshots` to verify full multi-day vertical debit spread lifecycles through the `close_dte >= 2` forced pre-expiry exit by accepting `1–13 DTE` watched exit quotes during snapshot decoding while strictly preserving the `14–45 DTE` entry gate.

## Scope

* In `internal/options/snapshot_adapter.go`:
  * Lower `decodeSnapshot`'s quote expiry floor from `day.AddDate(0, 0, 14)` to `day.AddDate(0, 0, 1)` (`1–45 DTE`, still failing closed on `<= 0 DTE` or `> 45 DTE`).
  * Keep `snapshotEntry` strictly enforcing `14–45 DTE` when opening a new vertical spread (fail closed if no valid `14–45 DTE` pair exists at entry).
* In `internal/options/replay_snapshots.go`:
  * Update the doc comment and ensure `ReplaySnapshots` carries a `14–45 DTE` entry cleanly across `13..2 DTE` daily watched snapshots with forced pre-expiry close at `close_dte >= 2` at natural Ask/Bid and zero inferred fills.
  * Preserve `tier3_locked: true`, `ROUTE_SHADOW_ONLY`, `options_live_unlock_usd: "2500.00"`, `$250` max loss incl. 4 fees, exact `money.Decimal` conservation.
* Add tests in `internal/options/replay_snapshots_test.go` and `internal/options/snapshot_adapter_test.go`:
  * Multi-day `15 DTE -> 8 DTE -> 2 DTE` forced-exit lifecycle replay.
  * `< 14 DTE` entry rejection in `snapshotEntry` / `ReplaySnapshots`.
  * `<= 0 DTE` and `> 45 DTE` decode rejection in `decodeSnapshot`.

## Verification

```bash
go test -race -p 2 ./internal/options/... ./test/archcheck/...
```

## Safety & Gates

* Zero live broker orders, zero `float64`, `tier3_locked: true`, `options_live_unlock_usd: "2500.00"`.

```yaml
allowed_paths:
  - internal/options/snapshot_adapter.go
  - internal/options/snapshot_adapter_test.go
  - internal/options/replay_snapshots.go
  - internal/options/replay_snapshots_test.go
  - docs/specs/FLEET-*.md
```

## Completion report

The four Go files above and this report (`docs/specs/FLEET-693.md`) are the entire change.
`snapshotEntry` lives in `replay_snapshots.go`. It shares the UTC calendar-day
entry check with `SnapshotTape`, the other consumer of the widened decoder.
Both skip ineligible pairs before pricing. The existing book still decides
when to close using only observed quotes.

The synthetic lifecycle test reserves a $247.40 debit and four $0.65 fees.
The 8 DTE mark keeps the position open. A $290 credit at 2 DTE yields $40
realized profit. The 1 DTE observation leaves the closed book unchanged,
distinguishing the forced exit from an explicit final close. Boundary tests
cover expired through 46 DTE quotes and selection from mixed expiries.

On Linux with Go 1.26.12, the race-enabled verification command above
passed together with `./test/options_replay/...`. The external synthetic
caller exercised SPY, QQQ and IBIT puts. No live or recorded market data
was required. Full delivery results are tracked in the pull request.
