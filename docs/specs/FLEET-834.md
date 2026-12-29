---
ticket: FLEET-834
issue: 681
base: 17822286d69cc8ebece2fc1f15f8223562d54616
scope: Offline synthetic Paper settlement and recovery
tier3_locked: true
route: ROUTE_SHADOW_ONLY
activation: false
---

# Publish a reconciled mock session

Run `gelt-barbell-paper -reconcile-fills /absolute/private/mock-journal`.
This exclusive mode uses the simulator's directory lock, canonical JSON
and in-process GET transcript. It reads no credentials and makes no
network requests. Use a dedicated operator-owned 0700 directory with
single-link 0600 regular files up to 4 MiB. Symlinks are refused.

Start with a simulator cycle created with a [frozen ledger](FLEET-816.md),
its permanent client ID markers and any outstanding sleeve claims. Supply
the same `sleeve-budget.json`, a later account snapshot in `post.json`
without an inline ledger, and `terminal.json` in mock-replies format.
Include one by-client-ID lookup per order in cycle order. Supply original
broker ID, cumulative quantity, average price and fee bps. A partial
(`partial_fill` or `partially_filled`) requires explicit `closed:true`.
Filled, canceled, expired and rejected outcomes follow lifecycle rules.

Reconcile the opening account's exact cash delta and all units against
terminal fills. Require explicit total and available BTC covering
0.000207247 BTC at both ends. Only excess inventory enters the strategy.
Crypto buys deduct base fees, sales deduct USD fees. Charge fees once and
release proportional basis on sale. Reject recurring or over-18-place
basis allocations. Require at least $50 virtual cash. Derive virtual
equity from current marks, preserving exact products for the $425 latch.
The budget, durable publication summary and deterministic stdout JSON
include `virtual_cash` and `virtual_equity`. The CLI projects the budget
back to its original ledger inputs for the planner, which always recomputes
equity from current marks. The existing simulator owns subsequent priority exits and latch
clearance.

Missing or inconsistent inputs, duplicate identities, unresolved fills,
conflicting history or invalid balances hold claims without changing the
budget. Under the journal lock, persist a digest-bound intent in
`publications.json`, latch a breach, then sync and rename the 0600 budget
and sync its directory. Materialize [normalized fills](FLEET-785.md) in
`paper.jsonl` and [safety evidence](FLEET-822.md) in `evidence.json`.
Zero fills contribute outcomes only. Confirm the cycle durably before
removing sleeve claims. A failed write may leave an incomplete publication.
Replay the identical inputs before advancing the simulator. The original
cycle ledger determines the result even after rename. Accept only the
old or committed projections for this transaction. Never mix legacy
evidence or concurrent uncoordinated writers into this private journal.
Digests detect corruption and do not authenticate the fixture source.

## Files and evidence

- `internal/barbellpaper/publisher.go` implements settlement and publication.
- `internal/barbellpaper/publisher_test.go` exercises exact accounting, refusals,
  and restart before rename, after rename, after drift publication and before unlink.
- `internal/barbellpaper/publish_drill_test.go` drives five synthetic NYSE sessions.
- `cmd/gelt-barbell-paper/main.go`, `reconcile_fills.go` and `reconcile_fills_test.go`
  isolate the command, exercise the CLI and consume its outputs with the
  planner and offline KPI reader.
- `docs/specs/FLEET-834.md` records this contract and drill.

Observed with `go test -v -run '^TestPublishFiveSessions$' ./internal/barbellpaper`

```text
5 sessions, 4 unique orders, 4 fills, $475.00 flat, $0.00 drift, BTC floor intact
```

The second session closes a partial execution and interrupts publication
before rename. The third rebalances. The fourth latches at exactly $425
after hours. The fifth sells the entire ETF position at the next open
despite a rebound. Partial fills remain adverse soak evidence.
