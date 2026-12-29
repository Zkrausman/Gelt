---
ticket: FLEET-852
issue: 716
scope: Offline synthetic Paper settlement and restart evidence
tier3_locked: true
route: ROUTE_SHADOW_ONLY
status: NOT_QUALIFIED
owner_btc_floor: "0.000207247"
---

# Paper recovery matrix

Run `gelt-barbell-paper -verify-recovery-matrix fixture.json` with this local
selector. The fields are ordered. JSON whitespace is allowed.

```json
{"schema":"gelt.synthetic.recovery_matrix.v1","tier3_locked":true,"mock_lookup_prefix":"https://paper-api.alpaca.markets/v2/orders:by_client_order_id?client_order_id="}
```

Use a single-link regular JSON file of at most 4096 bytes, with no symlinks
in the path. The prefix is a transcript label. The existing simulator checks
the exact GET operation and generated client order ID before dispatch to its
private in-process RoundTripper. All nine identities already exist in the
synthetic transcripts. The selector supplies no account, credentials,
journal path, expected balances or order instructions. There is no external
transport, submission, cancellation or strategy qualification.

## What each restart proves

Two independent private `0700` journals each cover July 7–11, 2025 in
synthetic time. The first four days settle orders. The fifth tests a priority
exit. The starting virtual book has $500, a $50 reserve and two $225 caps.
Flat marks are $225 per GLD and $100,000 per BTC. The other $99,480 of
synthetic cash stays outside the book.

| Cycle | Terminal result | Virtual cash ($) | Equity ($) | Fees ($) | Strategy BTC |
| --- | --- | ---: | ---: | ---: | ---: |
| mixed | GLD filled, BTC buy rejected | 275.00 | 500.00 | 0.00 | 0 |
| expired_buy | No fill | 275.00 | 500.00 | 0.00 | 0 |
| rejected_buy | No fill | 275.00 | 500.00 | 0.00 | 0 |
| canceled_buy | Partial BTC buy | 266.00 | 499.9775 | 0.0225 | 0.000089775 |
| fund_btc | BTC buy filled in a fresh journal | 275.00 | 500.00 | 0.00 | 0.00225 |
| expired_sell | No fill | 275.00 | 500.00 | 0.00 | 0.00225 |
| rejected_sell | No fill | 275.00 | 500.00 | 0.00 | 0.00225 |
| canceled_sell | Partial BTC sale | 490.46 | 499.46 | 0.54 | 0.00009 |

Each cycle plans from the previous committed budget. The matrix observes
pending identities through `Simulate`, then interrupts the existing publisher
at `before-release` after durable confirmation. It verifies the terminal
observations, including broker identity and fees, then restarts with
`PublishFills`. Buy claims must still match at interruption and disappear
after restart. Sells have permanent ID markers and a confirmed cycle.
Only buys have removable sleeve claims. All permanent markers survive.
The four standalone zero-fill cases preserve the committed budget bytes
and inode and add no fill row. A second replay must reproduce the entire
journal and summary without a duplicate fill or receipt.

The check uses exact decimal arithmetic for each close. Virtual cash plus
marked positions must equal virtual equity. Equity plus fees must equal
$500. Subtracting strategy BTC from both total and available BTC must
independently leave exactly 0.000207247 BTC. The 25 bp fee on the partial
buy leaves $8.9775 in BTC. The partial sale incurs $0.54 in USD and leaves
$9 in BTC. Both priority exits must defer with `CRYPTO_MINIMUM`, no order,
no mock reply and no change to journal contents.

## Refusal evidence

With the fourth buy pending, replace one fixture at a time and attempt
publication. Restore the original bytes after each refusal.

- `stale_history` restores a genuinely committed `publications.json` with a
  valid digest and matching budget but two missing zero-fill receipts.
- `corrupt_digest` and `truncated_history` alter that log's digest or remove
  the closing byte. `torn_fill` cuts the last record in `paper.jsonl`.
- `wrong_broker` changes the terminal broker ID. `short_total` places total
  and available BTC below the floor. `short_available` reduces only available
  BTC. `cash_mismatch` increases the closing cash by $0.000000000000000001.

All eight attempts must return a hold and an empty publication. The file set
and bytes, including the pending claim, must stay identical. The committed
`sleeve-budget.json` must keep its inode. The restored input must then settle.
A failed invariant, invalid selector or journal error exits nonzero without
a success report. Temporary journals are removed on success and failure.

## Sample evidence

The command emits one deterministic JSON object. This projection uses
`jq 'del(.cycles) + {cycle_count: (.cycles | length)}'` on its output.

```json
{
  "schema": "gelt.synthetic.recovery.v1",
  "tier3_locked": true,
  "route": "ROUTE_SHADOW_ONLY",
  "qualification": "NOT_QUALIFIED",
  "owner_btc_floor": "0.000207247",
  "accounting_drift_usd": "0.00",
  "refused": ["stale_history", "corrupt_digest", "truncated_history", "torn_fill", "wrong_broker", "short_total", "short_available", "cash_mismatch"],
  "dust_deferred": 2,
  "cycle_count": 8
}
```

## Changed files and verification

- `internal/barbellpaper/recovery_matrix.go` runs the two journals and checks
  persisted evidence. `internal/barbellpaper/recovery_matrix_test.go` pins
  every close and refusal and exercises inconsistent fixtures.
- `cmd/gelt-barbell-paper/main.go` dispatches the isolated mode.
  `cmd/gelt-barbell-paper/recovery_matrix.go` bounds selector access.
  `cmd/gelt-barbell-paper/recovery_matrix_test.go` checks repeatability,
  unsafe inputs, cleanup, output failures and isolation from snapshot fetch.
- `docs/specs/FLEET-852.md` records scope and reproduction.

Run `go test -race -p 2 ./internal/barbellpaper ./cmd/gelt-barbell-paper ./test/archcheck`
and `go vet ./internal/barbellpaper ./cmd/gelt-barbell-paper`. Check the
complete diff with `golangci-lint run --new-from-rev=BASE ./...` and
`python3 scripts/diff_guard.py BASE HEAD`. The PR records exact revisions,
gate results and the independent review.
