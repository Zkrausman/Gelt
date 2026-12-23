---
ticket: FLEET-652
base: 01943d1b40aab730e314d6aa4f2ad338de7a888f
scope: Tier 1 offline simulated manifest books
tier3_locked: true
activation: false
---

# Hot-load v5.2 shadow books

The Linux manifest registry accepts a single `crypto-rules/v5.2` packet in
the version 1 envelope. The existing rules compiler validates
`regime_trend_filter`, `donchian_breakout_vol` and
`pairs_spread_reversion` for hourly or daily frames. Each book owns its
own indicator history, entry peaks and trailing stops. The simulated
forward loop still requires one cadence per tape.

## Contract and files

- `internal/shadowfleet/config.go` shares strict envelope decoding between
  the registry and the legacy loader. The legacy feed and single-leg
  replay retain their existing rule sets.
- `internal/shadowfleet/hot_reload.go` binds one evaluator per handle.
  The asynchronous scan still checks both directory snapshots before
  publishing the whole batch. Invalid or mixed packets quarantine the
  batch. Rescans and restarts from active handles preserve the last
  accepted close and all latches. New IDs warm independently from cash.
- `internal/shadowfleet/spine.go` converts validated OHLC strings to
  exact rationals. Every symbol becomes known at the same UTC close.
  A bad frame can be corrected and resubmitted before the next tick.
- `internal/shadowfleet/book.go` maps the evaluator's sorted rows back
  by symbol into `SimulatedClose.Targets` of type `[]rules.AllocationV51`.
  The ordered pair retains its numerator and denominator. Weight in whole
  basis points and the stop flag both follow the leg. Targets apply at
  the next open. The handle emits no same-bar fill or journal event.

## Synthetic verification

`internal/shadowfleet/hot_reload_test.go` checks atomic refusal, concurrent
snapshots, reversed lexical pair order, stop isolation, reload and restart.
`internal/shadowfleet/spine_test.go` checks both cadences beside v5.1,
including a Donchian breakout just 0.000000000000000001 above the channel.
The focused race run passed with the existing scan deadline.

```sh
go test -p 2 -race -count=1 ./internal/shadowfleet/... ./test/archcheck
```

The offline CLI check used `gelt-shadow-fleet -spine -mode live-forward`
with explicit temporary manifests, state and an invented local tape.
For each cadence the SOL/BTC ratio produced a 573 bps BTC target on
close 21. SQLite contained no fills at that close. Separate invocations
restored the pending target, bought 7.052906538 simulated BTC at 81.0405
on open 22, and sold the same quantity at 81.959 on open 23 after a stop.
Overlapping inputs and a complete retry left exactly two simulated fills.

No raw tape is committed. No broker, real market data, qualification,
service, spending or activation is involved. The owner's 0.000207247 BTC
reserve and Tier 3 lock remain unchanged.
