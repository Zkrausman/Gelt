---
ticket: FLEET-633
title: Incremental shadow spine for synthetic closed bars
base: e3c59e84e04305cc6aee8fec841385b20297a3f5
scope: Tier 1 offline simulation only
tier3_locked: true
activation: false
---

# Simulated forward tick

Use the Linux CLI with explicit local fixtures and a dedicated private
state directory. The command consumes a finite array, prints the last
Cobalt view on stdout and exits. There is no feed client, listener,
watcher or broker adapter in this path.

```sh
gelt-shadow-fleet -mode live-forward -spine -state "$scratch/state" \
  -manifests "$scratch/manifests" -tape "$scratch/frames.json"
```

Each input item is one observation. This hourly example requires an
ETH/USD hourly manifest.

```json
[{"as_of":"2025-01-01T01:00:00Z","bars":[
  {"Symbol":"ETH/USD","T":"2025-01-01T00:00:00Z",
   "O":"100","H":"101","L":"99","C":"101","V":"20",
   "Timeframe":"1h","Closed":true}
]}]
```

Supply 1–3650 observations per invocation, up to 16 MiB. The optional
`-sha256` pins the exact supplied bytes. Use one cadence per state
directory, either 1h/1Hour or 1d/1Day. The simulated clock `as_of` must
equal the UTC open plus the interval, and may not lie in the future.
Explicit closed bars are required for every active symbol. Missing, stale,
duplicate, malformed or misaligned data stops advancement. A valid prefix
already committed before a subsequent error remains durable.

## Order of operations

1. Scan the supplied manifest directory through `SyncManifestDir` before
   each new tick. Validate the staged batch before stepping any handle.
   Existing strategies retain their state even after source file removal.
   A conflicting or quarantined batch leaves the checkpoint unchanged.
   There may be 1–16 strategies and up to six symbols.
2. Apply v4/v5 replay decisions or the previous close's v5.1 targets at
   the new open. Fractional target rebalancing uses shared cash within
   one strategy, sells before buys, 1e-9 quantity lots, a $10 minimum
   gross fill, and manifest fees and adverse slippage. Distribute pooled
   cash equally across legs for display. Verify each simulated fill
   through execsim and the book's own governor. Mark the reserved
   0.000207247 BTC outside strategy cash, sellable quantity and loss
   limits. A halted book stops entering and remains marked at each close.
3. Evaluate the locked v2 policy and preview the simulated router against
   the last committed lifecycle prefix before recording the new decision.
   Each optional `evidence` array uses the existing synthetic qualification,
   slippage and decay fields bound to `strategy_id`, `rule_digest` and
   `bar_ts` (open). The tick supplies replay mode, counts actual shadow
   fills and credits whole observed shadow days. Missing evidence earns
   no promotion. Inputs cannot request stages or grant permissions.
   The minimums are seven days and 15 shadow trades plus historical gates.
   Daily paper tenure requires 90 qualified days and never unlocks Tier 3.
   The existing daily tenure and decay rules give no daily credit for an
   hourly interval. A safety breach can demote on its detection bar.
   The synthetic route records allocation or flatten decisions. It has
   no external inventory and never treats shadow fills as paper fills.
4. Insert the whole tick with one `FleetStore.ImportJSONL` transaction.
   Publish the Cobalt files only after commit. SIGINT and SIGTERM stop
   before another transaction and let an in-flight commit and projection
   finish.

## Restart and exports

`forward/fleet.db` is authoritative. Strategy registrations, market bars,
fills and lifecycle receipts use native tables. The receipt's
`metrics_json` includes the exact post-close strategy state, lifecycle
metrics and simulated route. The first receipt of each batch also carries
the observation and newly enrolled manifest bytes and filenames. This
preserves vector positions and recurring rational values that cannot fit
the v1 scalar virtual book. No rounded substitute or additional schema
is written. The initial source binds the first observation, enrollment
and policy bytes.

A single writer holds a directory lock. A fresh process reconstructs
signal, risk and lifecycle state from committed inputs in private scratch
space and compares every generated row with SQLite before continuing.
Recovery cost grows with history. Only new observations are imported.
Supply the next frame or a matching contiguous suffix through the last
commit followed by new frames. Older, conflicting and gapped retries fail.

`forward/current` points to one close directory containing
`fleet.export.json`, `snapshot.json` and `routes.json`. The first two
are Cobalt's fleet and lifecycle sources. They retain the synthetic
REPLAY label. A restart repairs an interrupted publication from SQLite.
No live-forward runtime, account, service, orders or credentials are used.

## Changes and evidence

- `internal/wiring/forward.go` and `forward_test.go` integrate and test
  enrollment, isolated risk, six-symbol rotation, routing, invalid input,
  interrupted publication and recovery.
- `cmd/gelt-shadow-fleet/main.go` and `main_test.go` select the fixture
  mode, compare SQLite row streams and three exports from independent
  processes, and exercise both signal drains. Replay and its existing
  negative cases remain unchanged.
- `go test -p 2 -race -count=1 ./internal/wiring/... ./cmd/gelt-shadow-fleet/... ./test/shadow_e2e/... ./test/archcheck`
  passed. `TestArchitecture` reported zero M1, M2, W and 17 findings,
  one pre-existing L finding and `new=[]`.
- The process fixture compared an uninterrupted 24-bar run with a fresh
  process retry after a committed fill, incremental continuation and
  restarts after both signals. Each final journal held one simulated
  fill and 24 lifecycle receipts. The daily fixture promoted after its
  15th shadow fill and demoted on the next bar's slippage breach.
- A separate credential-free CLI run processed 169 synthetic hourly
  frames in 2.715 s. SQLite contained 169 receipts and 167 fills.
  Hour 167 held at six complete days, hour 168 promoted at seven and
  hour 169 demoted on a simulated 11 bp slippage drift.
