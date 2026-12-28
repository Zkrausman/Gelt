---
ticket: FLEET-796
issue: 603
risk: high
tier: offline
status: offline-candidate
---

# Dual-leg Barbell Paper reconciliation

## Scope and files

- `internal/barbellpaper/{input,plan,mock}.go` and `{plan,mock}_test.go` validate inputs, calculate exact deltas and replay synthetic HTTP exchanges.
- `cmd/gelt-barbell-paper/{main,main_test}.go` wire the planner, fixture player and observer audit.
- `test/archcheck/graph_test.go` and `scripts/diff_guard.py` register the command and classify the package at layer 3. Only the historical base may lack this command. `scripts/test_diff_guard.py` exercises that transition and missing-root failures.
- `docs/specs/FLEET-796.md` records the offline contract and evidence.

## Inputs and plan

`gelt-barbell-paper --forward barbell.invvol.forward.json --snapshot account.json`
defaults to `--dry-run`. It reads two local files and prints one deterministic
`gelt.barbell.paper.plan.v1` JSON record. The frozen account timestamp supplies
the clock. Input keys follow the declared order. Whitespace is optional.
Use the original locked, shadow-only lowvol invvol v1 receipt. Its UTC daily
`as_of` is the decision bar. History anchors and caps are checked. Episode
metadata is opaque. An active target expires after 24 hours. A breaker can
still flatten stale or warmup targets.

A snapshot supplies complete long positions, cash net of pending commitments
and available units net of fees and holds. Use cents for USD balances and
nine fractional places for quantities and marks. An omitted asset is flat.
After `positions`, include `pending_buys` with the symbols of all open or
uncertain buys. Omission asserts none. Each listed symbol blocks further
buys across its sleeve, including a rotation. Sells remain eligible.

```json
{"at":"2025-07-02T13:30:00Z","equity":"500.00","free_cash":"275.00","positions":[{"symbol":"GLD","qty":"1.500000000","available":"1.500000000","price":"150.000000000"}]}
```

Each selected holding targets the smaller of its published allocation and
$225. The two published caps sum to $450. Excess stays idle. The initial
$500 funds at most $225 + $225 while protecting $50. ETF buys take cash
first. Buys round down to cents, require $100 ETF or $150 crypto for a new
position and never spend projected proceeds. Rotations wait for a fresh
snapshot showing the previous holding cleared. Sells use whole nine-place
quantity increments. Subtract 0.000207247 BTC from both total and available
inventory before sizing. Full exits take every tradable unit. Existing
sub-$10 crypto dust stays explicitly deferred until executable. Partial
sales retain a target of at least $150.

At account equity at or below $425 or a forward breaker latch, every owned
strategy position receives a priority zero target. Empty sleeve selections
also trigger priority exits. Closed ETF sessions, insufficient free units
and the crypto minimum retain the intent with a reason and omit its order.
The Macro-6 selector uses GLD, QQQ, SMH, TLT and XLE with SPY as benchmark.
`etfshadow.Sessions` pins NYSE 2025–2027, 09:30 inclusive to 16:00 exclusive
New York time, with weekends, full holidays and 13:00 early closes enforced.
Crypto runs independently around the clock.

## Offline journal and drift

Adding `--dry-run=false --mock-replies replies.json --mock-journal DIR`
requires an existing dedicated directory and an ordered array of scripted
responses. Only an in-process RoundTripper is available. Real execution
requires future owner authorization and separate implementation.
Each fixture has `url`, integer `status`, optional `retry_after` and `body`
in that order. The URL must exactly match the operation under
`https://paper-api.alpaca.markets`. Redirects fail closed. Every order
first looks up `GET /v2/orders:by_client_order_id?client_order_id=<ID>`.
Only status 404 with body `{"code":40410000,"message":"order not found"}`
permits a claim for `POST /v2/orders`. Acknowledgements use status 200 with
body fields `client_order_id`, `symbol`, `side`, `status` in order. Transient
GETs have three attempts within ten seconds and accept integer `retry_after`
seconds. The mock report maps IDs to `existing`, `submitted` or `hold`.

IDs hash the UTC bar, sleeve, symbol, side and exact target hash. Reuse the
same directory across restarts. An exclusive 0600 `<client_order_id>.json`
holds the order DTO (market, day or gtc, buy notional or sell qty) and is
synced with the directory before POST. Observed orders also reserve the ID.
Even a torn marker blocks a subsequent POST. Ambiguous results, redirects
and denials return failure. Recovery repeats lookup without automatic release.
Each journal covers one reconciliation cycle. Before a buy, an exclusive
`crypto-buy.json` or `etf-buy.json` records the same order and blocks any
second buy in that sleeve across bars and restarts. The simulator never
clears these claims. A new cycle requires independent reconciliation of
the original orders, terminal status, fills, fees and account balances.

`--audit-paper-drift shadow.jsonl paper.jsonl` reads distinct normalized
FLEET-785 files. Use the client ID as `idempotency_key` alongside symbol,
side, fill_price and explicit fee_bps. The CLI calls the layer 4 observer
directly for the WireDecimal receipt with the default 10 bps threshold.

## Verification

Synthetic fixtures cover calendar boundaries, cash, entry floors, breaker
priority, constrained sells, reboot, concurrent claims, errors and drift.
Focused Go tests with and without race detection, build, vet and lint
passed for both packages on Go 1.26.12. The command adapter and historical
base checks passed. The graph reached 50 of 51 packages with one existing
island, zero new islands, zero inversions and zero M2 findings.
