---
ticket: FLEET-922
issue: 851
tier: 1
synthetic: true
tier3_locked: true
---

# Normalize synthetic SIP ask sizes

Run `gelt-execsim -normalize-equity-quotes quotes.json` with one local
UTF-8 JSON fixture of at most 16 KiB. The command uses the existing guarded
fixture reader. It has no market data, account or order access.

```json
{
  "schema": "gelt.synthetic.equity_quotes.v1",
  "tier3_locked": true,
  "synthetic": true,
  "quotes": [
    {"session_date":"2025-10-31","feed":"sip","size_unit":"round_lots","schema_era":"pre_2025_11_03_cta_utp","ask":"100","size":"1"},
    {"session_date":"2025-11-03","feed":"sip","size_unit":"shares","schema_era":"post_2025_11_03_shares","ask":"100","size":"100"}
  ]
}
```

Each row declares the exchange session date, feed, unit and era. The
fixture models only SIP with a standard 100-share round lot before
2025-11-03. From that session onward the size is already in shares.
The date checks both labels. It never supplies a missing label.

Ask and size are positive base-10 strings. All decimal strings, including
products, must fit the 128-character wire limit. The command preserves
input order and fields in `gelt.execsim.equity_quotes.v1` and adds
`shares`, `displayed_depth_usd` and `fill_guaranteed: false` per row.
Displayed depth is ask times shares. It conveys no execution probability.
Any invalid fixture, unsupported feed, missing or contradictory metadata,
duplicate field or unrepresentable product fails the whole batch with
`UNAVAILABLE_UNIT_CONVERSION` and no report.

## Files and evidence

- `internal/execsim/quote_units.go` and `internal/execsim/quote_units_test.go`
  cover exact conversion, the cutoff, invalid pairs and arithmetic bounds.
- `cmd/gelt-execsim/main.go`, `cmd/gelt-execsim/quote_units_cmd.go` and
  `cmd/gelt-execsim/quote_units_cmd_test.go` expose and exercise the command
  through `run`. The golden report requires 100 shares and $10,000 displayed
  depth on both rows. The one-share control at $100 yields $100. A separate
  case preserves a price increment of 10⁻²¹ through multiplication.
- `docs/specs/FLEET-922.md` records the fixture and expected results.

Run `go test -race ./internal/execsim/... ./cmd/gelt-execsim/...` and
`python3 scripts/diff_guard.py "$(git merge-base origin/master HEAD)" HEAD`.
