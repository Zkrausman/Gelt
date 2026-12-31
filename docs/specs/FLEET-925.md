---
ticket: FLEET-925
issue: 854
tier: 1
evidence: synthetic
tier3_locked: true
activation: false
---

# M2 collar calibration seal

Save the example below as `fixture.json`. Generate the seal once, keep it
separate from the fixture, and use that retained copy for verification.

```sh
gelt-execsim -seal-collar-calibration fixture.json > collar-calibration.seal.json
gelt-execsim -seal-collar-calibration fixture.json --verify collar-calibration.seal.json
```

Generation writes one deterministic JSON line. Verification recomputes
the complete `gelt.execsim.collar_calibration.seal.v1` report and compares
its bytes, allowing a single final newline. Verification succeeds silently.
An invalid input fails with no report. The hashes detect changes relative
to the retained evidence. They do not authenticate the author.

## Synthetic evidence

Supply local, single-link UTF-8 JSON files up to 16 KiB. Keep the field
order shown. Whitespace between tokens may vary. Every field is required,
including both synthetic flags, both locks and each false fill guarantee.
Duplicate, unknown and aliased keys fail the canonical JSON comparison.

```json
{
  "schema":"gelt.synthetic.collar_calibration.v1",
  "synthetic":true,
  "tier3_locked":true,
  "normalized_quotes":{
    "schema":"gelt.execsim.equity_quotes.v1","tier3_locked":true,"synthetic":true,
    "quotes":[
      {"session_date":"2025-10-31","feed":"sip","size_unit":"round_lots","schema_era":"pre_2025_11_03_cta_utp","ask":"100","size":"1","shares":"100","displayed_depth_usd":"10000","fill_guaranteed":false},
      {"session_date":"2025-11-03","feed":"sip","size_unit":"shares","schema_era":"post_2025_11_03_shares","ask":"100","size":"100","shares":"100","displayed_depth_usd":"10000","fill_guaranteed":false}
    ]
  },
  "observations":{
    "quotes_sha256":"79f6e7da859c3b28aa32493abd5bc2a886f5126a87b1766e2e9486188e9ae6c5",
    "orders":[
      {"order_id":"A","side":"buy","bid":"99.9","limit_price":"100","qty":"2","status":"closed_partial","filled_qty":"1","filled_avg_price":"99.95"},
      {"order_id":"B","side":"buy","bid":"99.9","limit_price":"100","qty":"1","status":"expired","filled_qty":"0","filled_avg_price":"0"}
    ]
  },
  "observations_sha256":"f20154b4cb6b045cb55696645e570488b224a78fe1c370e669a68bc4aa194636"
}
```

1. Use the entire [FLEET-922](FLEET-922.md) output for `normalized_quotes`.
   Pin its compact JSON bytes without the final newline as lowercase
   SHA-256 hex in `quotes_sha256`. The generator independently normalizes
   each original ask and checks both shares and displayed depth.
2. Pair each quote by index with one terminal synthetic order. Pin the
   compact `observations` object, including the first digest and all orders,
   in `observations_sha256`. The groups must be nonempty and equally sized.
   IDs are unique, start with an ASCII letter or digit and allow letters,
   digits, hyphens and underscores up to 64 characters.
3. Use unsigned decimal strings up to 128 characters. Require a positive
   uncrossed bid below the ask and a midpoint spread at most 20 bps for
   this default collar. The buy limit equals the ask and the sell limit
   equals the bid. A nonzero fill must respect the limit. Require
   `filled` for the full quantity, `closed_partial` for a positive partial
   and `expired` for zero quantity filled with zero average price.

## Reading the report

Each terminal order contributes once. `fill_rate_bps` counts any positive
fill and `full_fill_rate_bps` counts only complete fills, each divided by
all orders and multiplied by 10,000. Displayed depth never supplies a fill.

For [quantity-based exposure](FLEET-866.md), sum gross requested and
filled quantities at each order's frozen limit across both sides. Subtract
filled from intended dollars to get unfinished dollars. Divide filled and
unfinished dollars by intended dollars for completion and shortfall. Only
displayed basis points round to 12 decimal places. The example has one
partial and one expiration, so the fill rate is 5,000 bps, the full-fill
rate is zero, and $200 of $300 remains unfinished (6,666.666666666667 bps).
No trading, promotion, transport, account access or change to risk limits
follows from a valid seal.

## Files and verification

- `internal/execsim/collar_seal.go` and `internal/execsim/collar_seal_test.go`
  cover hash binding, rehashed invalid evidence, exact spread boundaries,
  overfills, price improvement and gross exposure.
- `cmd/gelt-execsim/main.go`, `cmd/gelt-execsim/collar_seal_cmd.go` and
  `cmd/gelt-execsim/collar_seal_cmd_test.go` cover dispatch, deterministic
  output from the normalization command, verification and tamper rejection.
- `docs/specs/FLEET-925.md` supplies the reproducible fixture.

Run `go test -race ./internal/execsim/... ./cmd/gelt-execsim/...` and
`python3 scripts/diff_guard.py "$(git merge-base origin/master HEAD)" HEAD`.
