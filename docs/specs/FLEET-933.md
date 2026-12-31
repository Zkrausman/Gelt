---
ticket: FLEET-933
issue: https://github.com/Zkrausman/Gelt/issues/870
base: e13bb084ae26d32a9106e638910f0b5dc3cf2a23
scope: Tier 1 synthetic expanded ETF replay
tier3_locked: true
route: ROUTE_SHADOW_ONLY
holdout_accessed: false
---

# Simulate expanded low volatility

Run the offline command with one absolute path.

```sh
gelt-shadow-fleet simulate-gics-expanded -fixture /private/example.json
```

The operator spelling `-op simulate-gics-expanded` also works. Use a clean,
single-link, owned 0600 JSON file up to 1 MiB inside an owned 0700 directory
outside repositories. Symlinks, data lake paths and case-insensitive
`sealed-holdout` path tokens are refused. Supply only generated inputs.
The synthetic source label is a declaration of provenance.

The JSON object requires `source` set to `synthetic`, `tier3_locked` set to
true, `route` set to `ROUTE_SHADOW_ONLY`, a nonnegative integer `min_hold`
and a `bars` object. Optional `cash_park` takes `BIL`, `SGOV` or the default
empty string for zero-yield cash. Unknown and duplicate fields fail closed.

Provide exactly XLB, XLC, XLE, XLF, XLI, XLK, XLP, XLRE, XLU, XLV, XLY,
GLD, IEF, TLT, BIL, SGOV and SPY. Each symbol maps to an array of at least
200 aligned, consecutive synthetic weekdays at UTC midnight, all before
2025-09-11. This synthetic calendar skips weekends only. Each row has
positive prices with the open and close inside the low to high range.

```json
{"t":"2024-01-01T00:00:00Z","o":100,"h":103,"l":99,"c":102}
```

## Decisions and balances

Starting on close 200, compare SPY with its trailing 200 closes including
that close. Above the average, rank sectors, GLD, IEF and TLT using the
existing squared positive 120-session gain divided by 20-return variance.
Skip zero variance and break ties alphabetically. An empty ranking exits
to cash. Only lateral switches between ranked funds wait for `min_hold`
open-to-open sessions. SPY at or below the average targets cash or the
chosen park immediately. No trade occurs until the next open. The final
signal remains unfilled. Target records the close signal even if an
opening gap changes what can safely fill.

Start with $225 ETF cash. The $50 reserve and $225 other sleeve stay
separate and fixed. Retained shares drift with prices. Each new entry
uses at most $225 including fees, with the existing $100 entry floor.
Charge 10 bps on each sale and purchase, including both sides of a park.
The receipt uses exact decimal or rational amounts. Cash and final marked
equity are ETF-only. The account starts at $500. At or below $425 or 85%
of peak, latch the breaker, liquidate at the next available open and stay
flat. Check the open, sale proceeds and projected post-buy value before
committing a replacement. No rejected buy fee is charged.

The command writes one deterministic `NOT_QUALIFIED` JSON receipt to
stdout. Invalid input exits 1 without a receipt. There is no collection,
credential access, order route, persistent state, promotion or activation.

## Files and verification

- `internal/etfshadow/gics_expanded.go` validates panels and simulates one book.
- `internal/etfshadow/gics_expanded_test.go` checks timing, switches, the
  SPY boundary, cash drag, cap, breaker and incomplete or disordered rows.
- `cmd/gelt-shadow-fleet/main.go` dispatches the opt-in command.
- `cmd/gelt-shadow-fleet/gics_expanded_cmd.go` reads private JSON and emits the book.
- `cmd/gelt-shadow-fleet/gics_expanded_cmd_test.go` exercises real CLI dispatch
  with generated fixtures, future mutations, bad paths and malformed JSON.
- `docs/specs/FLEET-933.md` defines the contract and verification cases.

A flat $225 park round trip buys $225 / 1.001 and sells the same notional.
The expected ending value is $225 × 999 / 1001. Idle cash stays at $225.
Run `go test -race -p 2 ./internal/etfshadow ./cmd/gelt-shadow-fleet` and
`python3 scripts/diff_guard.py e13bb084ae26d32a9106e638910f0b5dc3cf2a23 HEAD`.
Record exact commit, check outcomes and review in the draft PR.
