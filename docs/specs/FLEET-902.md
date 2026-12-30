---
ticket: FLEET-902
issue: 809
base: ffcdd3b3baa7f4c5b0ae56e9b82870e1810fc2d4
tier: 1
evidence: synthetic
tier3_locked: true
shadow_only: true
options_live_unlock_usd: "2500.00"
route: ROUTE_SHADOW_ONLY
status: NOT_QUALIFIED
---

# Compare collar costs and gross breakeven

Run `gelt-execsim tier3-breakeven-matrix --profiles profiles.json` with the
invented fixture below. Each row prices an independent round trip conditional
on both orders filling. The command never queries a venue or an account.
It cannot qualify a strategy, allocate funds or authorize orders. The $2,500
options reference carries no unlock authority.

## Synthetic input

```json
{
  "schema":"gelt.synthetic.tier3_breakeven_matrix.v1","synthetic":true,
  "tier3_locked":true,"shadow_only":true,"options_live_unlock_usd":"2500.00",
  "profiles":[
    {"id":"fund","market":"alpaca_etf","notional_usd":"225","spread_bps":"2","maker_offset_bps":"0","maker_bps":"0","taker_bps":"0","contract_fee_usd":"0"},
    {"id":"crypto","market":"alpaca_crypto","notional_usd":"225","spread_bps":"4","maker_offset_bps":"1","maker_bps":"10","taker_bps":"25","contract_fee_usd":"0"},
    {"id":"advanced-a","market":"coinbase_advanced","notional_usd":"225","spread_bps":"4","maker_offset_bps":"1","maker_bps":"5","taker_bps":"30","contract_fee_usd":"0"},
    {"id":"advanced-b","market":"coinbase_advanced","notional_usd":"225","spread_bps":"4","maker_offset_bps":"1","maker_bps":"2","taker_bps":"8","contract_fee_usd":"0"},
    {"id":"vertical","market":"debit_vertical","notional_usd":"105","spread_bps":"20","maker_offset_bps":"10","maker_bps":"0","taker_bps":"0","contract_fee_usd":"0.65"}
  ]
}
```

Supply a clean local UTF-8 JSON file up to 16 KiB. The existing fixture
reader rejects links, hidden components, traversal and holdout paths.
Every field is required exactly once with the spelling shown. Unknown
fields, nulls, duplicate keys, extra documents, a missing lock or a change
to the exact unlock string fail without emitting a partial report.

Supply 5–32 profiles covering all four markets, including at least two
Coinbase Advanced tiers. Use a unique
`[a-z0-9][a-z0-9_-]{0,47}` ID for each tier. Monetary values and rates
are unsigned decimal strings with up to nine integer and twelve fractional
digits. Use no exponents, fractions or redundant leading zeros.

| Market | Reference account | Midpoint notional | Fee assumption |
| --- | ---: | --- | --- |
| `alpaca_etf` | $500 | $100–$225 | Zero commission |
| `alpaca_crypto` | $500 | $150–$225 | Per-side maker and taker bps |
| `coinbase_advanced` | $500 | $150–$225 | One profile per synthetic crypto tier |
| `debit_vertical` | $2,500 | One positive package debit up to $2,500, multiplier included | USD per contract per side, two legs |

Use zero for inapplicable fee fields. Profiles probe gross notionals before
fees. Barbell legs share the $500 reference with $50 reserved. Alternative
tiers never stack. These comparisons do not size orders, model queue
priority, infer volume tiers or check a vertical's payoff limits.

## Receipt and arithmetic

One compact `gelt.execsim.tier3_breakeven_matrix.v1` JSON line echoes the
four input locks, `live_allocated` of `"0.00"`, `ROUTE_SHADOW_ONLY` and
`NOT_QUALIFIED`. Rows sorted by ID contain the profile, `account_usd` and
two paths, `maker` on both sides and `taker` on both sides.

Let N be midpoint notional, A the reference account and S the full spread
in basis points. Require 0 < S < 10,000. The maker moves O bps from its own
touch on each side, with 0 ≤ O < S. Reaching the opposite touch would
cross. Maker round-trip spread drag D is 2O − S. A negative value records
conditional spread capture. Taker drag is S. The absolute dollar width
stays fixed as the mark moves.

For each path, r is its per-side rate in bps divided by 10,000, with
0 ≤ r < 1. Let c be the per-contract charge. At a flat mark the two
execution prices are symmetric, so their combined percentage fee is 2Nr.

- `round_trip_fees_usd` is F = 2Nr + 4c. A vertical pays one fee on each
  leg at entry and again at exit. `round_trip_fee_bps` is 10,000F/N.
- `collar_spread_drag_bps` is D. `spread_drag_usd` is ND/10,000.
- `total_cost_usd` is C = F + ND/10,000. The exit fee applies to the
  gain too, so `net_return_basis_usd` is B = N(1 − r).
- `required_gross_edge_bps` is E = 10,000C/B. A negative threshold means
  the assumed passive fills could absorb a small adverse move.
  `required_account_edge_bps` is EN/A, the same gross dollars relative
  to the whole account.

All dollar results are exact decimal strings. Basis points display twelve
fractional places. Account conversion uses the unrounded threshold.
The exact C and B retain recurring thresholds without a fractional wire value.

## Scope and verification

- `internal/execsim/tier3_breakeven_matrix.go` implements the Layer 2
  comparison. Its `_test.go` checks both tier paths, exact cash flows,
  profile order, boundaries and refusal of incomplete or unlocked fixtures.
- `cmd/gelt-execsim/main.go` dispatches to `tier3_breakeven_matrix_cmd.go`.
  Its `_test.go` checks stable locked JSON and rejects malformed profiles,
  unsafe paths and extra flags.
- `docs/specs/FLEET-902.md` records the schema and reference arithmetic.

Independent rational evaluation of entry and exit cash flows for all ten
example paths gives $1.125 in fees and $0.09 in spread on the Alpaca
crypto taker path. The $1.215 cost over $224.4375 of net basis requires
54.135338345865 trade bps or 24.360902255639 account bps. For the vertical,
four $0.65 charges plus $0.21 of spread require 267.619047619048 trade bps
or 11.240000000000 account bps.

```sh
go test -race -p 2 ./internal/execsim ./cmd/gelt-execsim ./test/archcheck
python3 scripts/diff_guard.py "$(git merge-base origin/master HEAD)" HEAD
```
