---
ticket: FLEET-638
title: Exact v5.1 allocations and atomic simulated manifest enrollment
scope: Tier 1 offline synthetic fixtures
base: a344b0f7ade3de05fab89e69546e721c4409232a
activation: false
---

# Rule and frame contract

`pkg/rules/v5_1.go` compiles one allocation rule. The Python emitter and
independent evaluator are in `research/intake/v5_1.py`. This is a complete
example packet for the existing version 1 manifest's single-element
`rules` array.

```json
{
  "schema": "crypto-rules/v5.1", "venue": "alpaca",
  "timeframe": "1h", "position": "LONG", "cash": "zero",
  "symbols": ["BTC/USD"], "feature": "bollinger_reversion",
  "window": 5, "band_mult_bps": 12000, "top_k": 0,
  "sizing": "rv20", "target_vol_bps": 25,
  "stop": "atr_trail", "atr_period": 4, "atr_mult_bps": 15000
}
```

All keys are required exactly once. Numeric fields are integers. The
window spans 2–365 bars, ATR spans 2–72 bars, active multipliers are
1–100000 basis points and per-bar target volatility is 1–10000 basis
points. Each frame contains one positive OHLC candle per expected symbol.
UTC opens align to the hour or day (`1h` or `1d`). Each candle becomes
known at its close, exactly one interval after its open. Missing, repeated,
out-of-sequence and late candles fail before the state advances.

- Reversion uses one symbol, `top_k=0` and the prior window. Enter
  strictly below the lower band and exit at or above the center.
  Bollinger uses the mean and population standard deviation. Keltner
  (`keltner_reversion`) uses a finite EMA seeded by the oldest close,
  alpha 2/(window+1), and the prior arithmetic mean of true ranges.
- `momentum_rotation` requires all six USD pairs for AVAX, BTC, ETH,
  LINK, LTC and SOL, `band_mult_bps=0` and `top_k` from 1 to 6.
  Rank positive close-to-close returns over the window, highest first,
  breaking ties by ascending symbol. An empty slot stays in cash.
- Compute population volatility of the last 20 simple returns through
  the decision close. Use exact rationals and integer square root to
  floor target basis points divided by that volatility. Cap at 10000,
  then divide by the number of slots, rounding down. Flat windows and
  warmup receive zero. A single-symbol rule uses one slot.
- Seed the peak with the entry decision close. On subsequent bars ratchet
  the stop to the greater of the prior stop and the highest observed
  peak less the current ATR multiple. True range includes the previous
  close when available. A close at or below the stop forces zero for
  that symbol on this decision. Outputs are next-open targets only.

## Simulated tick interface

`internal/shadowfleet/hot_reload.go` provides the Linux in-process API
for a later simulated tick consumer. Create a `NewManifestRegistry()`,
start `SyncManifestDir(ctx, dir)` and poll its buffered result channel
on a later tick. Overlap returns `ErrScanBusy`. `Snapshot()` returns
handles ordered by strategy ID. Pass closed bars in each handle's
`Symbols()` order to `Observe`. Legacy shadow-compatible v4/v5 packets
retain replay validation and produce in-memory journal events. A v5.1
book produces allocation rows. There are no orders or writes to journals.

The scan reads up to 1024 directory entries and 64 regular JSON files of
at most 64 KiB each. It checks directory identity and compares two file
snapshots around compilation. Publish all additions together, up to 64
active books. Quarantine reports offending filenames and reasons to the
caller and leaves files in place. A bad batch adds nothing. Correct or
remove the invalid input before retrying. Active filenames and strategy
IDs cannot be reassigned. Deletion never retires an active book.

A simulated loop can restart in the same process by passing its prior
snapshot into `NewManifestRegistry(existing...)`. The handles retain
warmup, latches, holdings and last accepted timestamps. There is no
process-crash recovery, daemon, watcher or change to runtime configuration,
risk policy, owner inventory, account access or deployment.

## Verification on synthetic inputs

- `pkg/rules/v5_1_test.go` and `research/intake/test_v5_1_parity.py`
  compare canonical packet and allocation bytes across six 64-frame
  vectors. Coverage includes both intervals, three features, ATR warmup
  longer than the retained price window, stops, sizing and prefix replay.
  Go also checks exact sizing, tie order and partial frame rejection.
- `internal/shadowfleet/hot_reload_test.go` exercises temporary directories,
  active state continuity, invalid batches, concurrent snapshots, restarts
  and duplicate closes. A local race run enrolled 64 synthetic books in
  60.01 ms. This measures one local scan and includes no runtime rollout.
- `go test -p 2 -race -count=1 ./pkg/rules/... ./internal/shadowfleet/... ./test/archcheck`
  passed. `TestArchitecture` reported M1, M2, W and 17 findings of zero,
  `new=[]` and one existing L finding.
- With sockets disabled, `python3 -m unittest discover -s research/intake`
  ran 34 tests. Only the pre-existing `test_batch.Feeds.test_loopback`
  errored when creating its HTTP server. All other 33 passed in isolation,
  including the three new tests. No existing assertion was changed.
