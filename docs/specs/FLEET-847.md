---
ticket: FLEET-847
issue: 701
base: f7d84c21e9043a10e60977c860c8fab981992a7b
scope: Tier 1 synthetic debit vertical roll bench
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
options_live_unlock_usd: "2500.00"
live_allocated: "0.00"
---

# Options roll bench

Compare exactly nine independent synthetic accounts. Cross inclusive
14–21, 21–35 and 30–45 calendar DTE entry windows with forced closes
at 2, 5 and 7 DTE, in that order. Overlap is intentional. The same
21-day expiry can enter both of the first two windows. No optimization,
selection, executable fills, account access, allocation or activation.

## Running the command

```sh
gelt-shadow-fleet -op options-roll-bench \
  -fixture /private/inputs/synthetic.json \
  -out /private/reports/grid.json -markdown /private/reports/grid.md
```

Only `-fixture` is required after the operation. Use clean absolute paths
outside repositories, owned 0700 parent directories and an owned,
single-link 0600 regular fixture of at most 8 MiB. The private reader
rejects symlinks and uses O_NOFOLLOW. Both optional reports are create-only
0600 files, published individually. A Markdown publication failure can
leave the JSON file. Successful stdout is compact JSON plus LF. Invalid
fixtures produce no receipt. No collection, credential or network flags.

The single fixture must include all five status and safety fields above
with exact values, `synthetic: true`, positive decimal strings for
`initial_cash_usd` and `spots` keyed by requested SPY, QQQ or IBIT,
and `contract_terms` keyed by every quoted OCC, even unused symbols.
Each standard value must be
`{"multiplier":"100","deliverable_shares":"100","adjusted":false}`.
Duplicate, unknown and missing fields are refused.

Supply `observations` in chronological order, one per consecutive NYSE
session, 2–256 total. Each `at` is an explicit canonical UTC RFC3339Nano
clock within 09:30–16:00 New York time, inclusive, ending at 13:00 on
pinned early closes. Each `quotes` array contains at least two unique compact OCC rows
sorted by symbol. One synthetic observation follows.

```json
{"at":"2025-02-07T15:30:00Z","quotes":[
  {"symbol":"SPY250221C00100000","bid":"1.40","ask":"1.50","timestamp":"2025-02-07T15:30:00Z"},
  {"symbol":"SPY250221C00105000","bid":"1.00","ask":"1.05","timestamp":"2025-02-07T15:30:00Z"}]}
```

## Protocol

For each eligible root, choose the cheapest positive natural debit below
strike width among adjacent same-expiry, same-right contracts in the
original chain. The long strike must be nearer the fixed fixture spot,
lower for calls and higher for puts. Chain order breaks ties. Future
quotes invalidate the fixture. Stale (over 15 minutes or from another
date), zero and crossed quotes cannot supply prices. Never bridge a bad
strike, replace held legs or use future availability to select an entry.

Use one standard contract per leg. Debit is 100 × (long ask − short bid).
Mark and close at 100 × (long bid − short ask). Charge $0.655 per leg at
entry and exit. Reserve both closing fees. Allocate in lexical root
order with aggregate outstanding debit plus all four fees capped at the
lesser of initial cash and $250. Settle credits before debit exits.
Refuse missing or invalid held marks, missing due quotes, impossible
exit credits and unfunded debit exits across the entire grid.

Force the original pair closed on the last pinned NYSE session on or
before expiry minus close DTE. Freed capital is available to other roots
immediately. A closed root may reenter on the next session. Do not force
a sale at tape end. Open positions retain risk and exit reserves, and
their actual close fields remain null.

## Report and synthetic example

`gelt.options.roll_bench.v1` binds the fixture bytes by SHA-256. The
report and each `grid` cell carry all five locks. Per-cell `rolls` identify
the contracts, natural prices, clocks, deadlines and actual simulated
DTEs. `fill_availability_ratio` divides root-sessions with a priceable
entry vertical by flat root-sessions with any observed in-band contract,
excluding a root's closing session. Count before funding. This measures
indicative quote availability only. `forced_close_compliance` divides
on-time modeled closes by deadlines reached. Both ratios are null when
their denominators are zero. Recurring ratios retain exact fractions.

Net P&L combines realized P&L after incurred fees and marked unrealized
P&L. Drawdown is the largest percentage loss from peak session equity,
including starting cash. Crossing drag sums 50 × the combined quoted
widths of both legs on each entry and exit. The natural prices already
incorporate this cost. Marks incur no fees or drag. Use exact money.Decimal
throughout and round only the Markdown drawdown column to six places.

Selected fields from the first cell of the synthetic CLI test follow.
A $50 debit and $75 sale leave $22.38 after four fees. The initial $35
mark and $1.31 entry fees reduce the $500 account by 3.262%.

```json
{"entry_dte_min":14,"entry_dte_max":21,"close_dte":2,"fees_usd":2.62,
 "net_pnl_usd":22.38,"natural_crossing_drag_usd":20,"max_drawdown_pct":3.262,
 "fill_availability_ratio":1,"forced_close_compliance":1,"open_count":0}
```

## Changed files and checks

- `internal/options/roll_bench.go` and `roll_bench_test.go` implement the grid and synthetic lifecycle tests.
- `cmd/gelt-shadow-fleet/main.go`, `options_roll_bench.go` and `options_roll_bench_test.go` dispatch and test the private CLI.
- `docs/specs/FLEET-847.md` records the protocol and example. Final check receipts belong in the PR.
