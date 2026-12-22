---
ticket: FLEET-630
title: Multi-asset daily and hourly shadow replay
scope: Tier 1 offline synthetic replay
base: f47f8bf8b4b16b9af6c83d1148d312965f7c7e30
activation: false
---

# Replay contract

Use a fresh private directory with `gelt-shadow-fleet -mode replay -spine
-state DIR -manifests MANIFESTS -tape BARS.json`. The command's original
help text still describes the old limits. The optional `-sha256` pin covers
the exact input bytes. No forward enrollment or account access is involved.

Supply 1–16 distinct single-leg manifest IDs. Their symbols must match the
tape exactly. Multiple books may share a symbol. The universe is any nonempty
subset of BTC, ETH, SOL, AVAX, LTC and LINK against USD. Supply one complete
UTC frame per interval, up to 3,650 frames and 16 MiB of JSON. Use the
existing Symbol, T, O, H, L, C and V fields. T is the start of the bar.
Optional Timeframe labels accept 1h/1Hour or 1d/1Day. Optional Closed must
be true. The reader sorts by timestamp and symbol, checks OHLCV and rejects
duplicate fields, missing or duplicate bars, mixed intervals, unfinished
bars and unknown symbols. Synthetic hourly bars are available at their end.

Daily v2/v3 profiles retain their existing compiler limits. V4 uses the
D-2 vote. The all-in ledger accepts a single binary vote, zero cash carry
and no intrabar stop. V5 uses the previous closed hour, with session,
hold, cooldown and trailing-stop state. Its shadow book uses the manifest
fee and slippage. Dated carry has no source in these tapes. Unsupported
profiles fail closed. The SQLite v1 exact-decimal constraint still rejects
recurring drawdowns. No observations, carry rates or owner marks are filled in.

## Implementation

- `internal/shadowfleet/{book,config,feed,run,spine,store,spine_test}.go`
  compile isolated books, walk frames in order, and append each accepted
  event using the existing journal format. Only the current frame reaches
  the decision code. The fleet export retains each native symbol and ID.
- `pkg/rules/{v4,v5,v5_test}.go` share the offline symbol set and maintain
  bounded vote history. The hourly test compares decisions to V5.Replay.
- `pkg/risk/{governor,governor_test}.go` separate the explicit synthetic
  constructor from the ordinary governor. Custom symbols cannot be loaded
  from JSON. The ordinary governor still enforces its three-symbol universe
  and minimum BTC floor. Only BTC-free shadow universes permit zero floor.
- `internal/wiring/{replay,ledger,risk,summary,edge_test}.go` retain separate
  books by ID, aggregate risk by symbol, mark the protected BTC lot once
  when BTC is present, and carry the loss baseline through the UTC day.
  Hourly fill IDs include time. Drift divides the existing 90% hypothetical
  allocation equally across distinct assets. Lifecycle remains locked.
- `test/shadow_e2e/multi_asset_wiring_test.go` checks hourly fills, journals,
  readback, shared market bars, receipt counts and Cobalt book IDs.

## Evidence

Synthetic CLI checks exercised the two limits separately. A 16-book,
six-symbol run over four hourly frames produced 24 market bars, 32 fills,
64 equity points and 64 receipts. A single LINK/USD v4 book over 3,650
flat daily bars produced 3,650 market bars, equity points and receipts,
with zero fills. The latter development run took 4m15s. The signal path
is incremental, but lifecycle still verifies the accumulated receipt journal
on each close. The full 16-by-3,650 combination was not timed.

`go test -race ./internal/wiring/... ./internal/shadowfleet/... ./pkg/rules/... ./pkg/risk/... ./test/shadow_e2e/... ./cmd/gelt-shadow-fleet/... ./test/archcheck`
passed on Linux with Go 1.26.12, two workers and the shared lock.
`TestArchitecture` reported M1 findings=0, W findings=0, 17 findings=0
and new=[]. Existing M2 and L debt remained unchanged.

The seven-book integration test took 0.34s under race. The full shadow
package took 0.783s normally and 4.917s in an isolated race run, with
5.095s in the combined race command and 5.171s during repository verification.
These Linux race measurements exclude the race detector exit sleep.
The five-second package target is sensitive to local runtime variance.
All 16 strategy journals from a second hourly CLI run matched byte for byte.

## Review correction

At `18d01299ec4739f8ac5edba8f37e315a521f027b`, a synthetic SOL book fell
from $1,000 to $900 while a LINK peer gained $100. Aggregate equity stayed
flat and the CLI incorrectly accepted the third frame. The replay now also
checks each strategy against its own UTC-day baseline and peak before
storage, excluding other books and the protected lot. The regression failed
before the correction and passed afterward. The CLI then stopped at tick 3
with DAILY_LOSS attributed to the SOL strategy and two lines in each journal.
All 16 successful hourly journals still matched. The corrected seven-package
race run passed with shadow_e2e at 4.997s.
