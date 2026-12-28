---
ticket: FLEET-782
issue: https://github.com/Zkrausman/Gelt/issues/579
base: 504962ca3575f69b3b7f0bc0303055340e59661e
scope: Offline single-quote execution simulation
tier3_locked: true
holdout_accessed: false
---

# Passive collar and spread veto

The first commit adds `CollarPolicy`, `EvaluateCollar` and the report in
`internal/execsim/collar.go`, with arithmetic and boundary tests in
`internal/execsim/collar_test.go`. The dispatcher in `cmd/gelt-execsim/main.go`
routes `collar` to `cmd/gelt-execsim/collar_cmd.go`. JSONL and failure tests
live in `cmd/gelt-execsim/collar_cmd_test.go`. This spec records the model
and evidence. No account, strategy, breaker, feed or broker code changes.

## Input

Run `gelt-execsim collar -max-spread-bps 20 -collar-bps 5` with one decision
per line on stdin. This synthetic example represents a $225 midpoint notional.

```json
{"strategy_id":"barbell","symbol":"GLD","side":"sell","qty":"2.25","maker_bps":"5","taker_bps":25,"quotes":[{"ts_utc":"2025-06-02T14:00:00Z","symbol":"GLD","bid":"99.9","ask":100.1,"bid_size":3,"ask_size":4,"source":"fixture"}]}
```

Both flags are required nonnegative decimals. The input uses the existing
decision fields and exactly one snapshot, including output from the
`quotes` command. Quantity accepts decimal or exact rational text.
Fee rates default to zero, so supply both rates to model venue charges.
`emergency_flatten` defaults to false. Set it per row for a $425 breaker
or one-bar FLATTEN_TO_ZERO exit. The caller determines that state.
`max_participation_pct` defaults to one and is a fraction in (0,1].
The Go API treats zero participation as unspecified. Normal CLI rows
require zero or absent `latency_quotes` and `k_bps`. Optional `ideal_bps`
does not affect this comparison. Paper receipts are outside this command.

The CLI writes one report per accepted row. Duplicate, unknown, null or
mistyped fields, malformed quotes, invalid flags and an empty stream fail.
A bad record stops the stream with a line number, preserving prior output.
The scanner uses the existing 4 MiB limit. No input files are opened.

## Execution assumptions

- Recompute the midpoint and spread from a valid, symbol-matched quote.
  Emergency takes precedence over the veto, offset, maker fee, participation
  and latency. Assume the full requested quantity can cross now at ask for
  buys or bid for sells. This deliberately assumes liquidity beyond displayed
  size for an emergency simulation. It cannot establish actual fillability.
- Otherwise veto strictly above the spread limit. Leave all quantity unfilled
  and charge zero cash and fees. The benchmark compares the same zero units,
  so a skipped trade earns no simulated savings.
- At or below the limit, move from bid for buys or ask for sells toward the
  other side by midpoint times offset divided by 10,000. At or beyond the
  opposite touch, cross at that touch and pay taker fees. Within the spread,
  assume a passive fill at the limit and charge maker fees. There is no
  queue, future quote, fill probability or adverse-selection model.
- Cap normal quantity at requested size and participation times displayed
  crossing size. For passive comparisons also cap it by participating
  same-side size. Compare exactly the same units on both paths.
- Keep prices fixed at the supplied quote and multiply both fee rates by
  1, 2 and 3. Each fee uses its own executed notional. Cash change is
  proceeds less fee on sells and negative outlay including fee on buys.
  Net savings equal 10,000 times the difference between simulated and
  market cash changes divided by midpoint notional. Preserve negative values.

All decisions use exact decimals. The `gelt.execsim.collar.v1` display
rounds once using WireDecimal strings with 18 places for quantities and
prices, 12 for USD and six for bps. Reject out-of-range results and positive
prices or quantities that would display as zero.

## Evidence

The eight focused collar tests passed on Go 1.26.12. A standalone build
replayed the example, a widened bid of 80 and the same wide quote with
emergency flatten enabled. Two passes produced identical stdout. The
Linux network syscall trace was empty. A duplicate emergency flag exited
1 with no stdout.

| Synthetic sell | Filled units | Price | Fee at 1x | Net savings at 1x / 2x / 3x (bps) |
| --- | ---: | ---: | ---: | --- |
| Passive | 2.25 | 100.05 | 0.11255625 | 34.972500 / 54.945000 / 74.917500 |
| Wide spread | 0 | 0 | 0 | 0 / 0 / 0 |
| Emergency | 2.25 | 80 | 0.45 | 0 / 0 / 0 |

These are conditional offline estimates. They grant no authorization to
trade or change routing.

The M1 architecture gate requires exact values throughout internal/execsim.
The corrected CollarReport and CollarTier retain money.Decimal values
including recurring fractions. Only the CLI converts them to WireDecimal.
TestArchitecture passed with 48/49 reachable, no new islands or layer
inversions and zero M1, M2 or W findings. An independent decimal check
compared 192 synthetic decisions across 576 tiers.
