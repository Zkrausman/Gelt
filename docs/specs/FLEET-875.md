---
ticket: FLEET-875
issue: 760
title: Offline fee schedule and breakeven audit
scope: Synthetic execution costs for a $500 account
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_accessed: false
---

## Run the audit

```sh
gelt-execsim tier3-fee-audit --profiles profiles.json
gelt-execsim tier3-fee-audit --profiles profiles.json --format md
```

The default format is `json`. The only other format is `md`. Each flag may
appear once, in either order. Supply a clean local UTF-8 `.json` path to a
regular file of at most 16 KiB. The existing fixture reader rejects links,
hidden path components and holdout paths. Errors produce no partial report.

Each profile is a hypothetical venue or fee tier. All prices and rates
below are invented. The audit never looks up a schedule, infers a volume
tier, reads account credentials or sends an order.

```json
{
  "schema": "gelt.synthetic.tier3_fee_audit.v1",
  "tier3_locked": true,
  "synthetic": true,
  "profiles": [
    {"id":"crypto-a","asset":"crypto","unit_usd":"100000","lot_step":"0.0001","minimum_usd":"10","spread_bps":"4","maker_bps":"10","taker_bps":"25","contracts_per_unit":0,"contract_fee_usd":"0"},
    {"id":"crypto-b","asset":"crypto","unit_usd":"100000","lot_step":"0.0001","minimum_usd":"10","spread_bps":"4","maker_bps":"5","taker_bps":"30","contracts_per_unit":0,"contract_fee_usd":"0"},
    {"id":"fund","asset":"etf","unit_usd":"37","lot_step":"0.03","minimum_usd":"100","spread_bps":"1","maker_bps":"0","taker_bps":"0","contracts_per_unit":0,"contract_fee_usd":"0"},
    {"id":"vertical","asset":"defined_risk","unit_usd":"105","lot_step":"1","minimum_usd":"0","spread_bps":"20","maker_bps":"0","taker_bps":"0","contracts_per_unit":2,"contract_fee_usd":"0.65"}
  ]
}
```

All fields are required. Keys are case-sensitive and unique. Unknown or
null fields, trailing documents and either boolean other than true fail
the whole audit. Provide 1–32 profiles in comparison order. Each `id` must
match `[a-z0-9][a-z0-9_-]{0,47}` and be unique.

| Field | Meaning |
|---|---|
| `asset` | `crypto`, `etf` or `defined_risk` |
| `unit_usd`, `lot_step` | Positive price per unit and quantity increment. An options unit is one debit package with multiplier included. Its step must be integral. |
| `minimum_usd` | Minimum rounded gross notional. Crypto profiles must specify at least $10. |
| `maker_bps`, `taker_bps` | Per-side fee rates, each below 10,000 bps. The zero-commission `etf` profile requires both to be zero. Its spread can be nonzero. |
| `spread_bps` | Full round-trip spread charge below 10,000 bps |
| `contracts_per_unit` | Integer count across all legs per package per side, 1–100 for options, zero otherwise |
| `contract_fee_usd` | Fee per contract per side, zero for crypto and ETFs |

Prices, steps, minimums, fees and rates use unsigned decimal strings with
up to nine integer and twelve fractional digits. Omit exponents, fractions
and redundant leading zeros. Only the contract count is a JSON integer.

## Read the results

For each profile the audit independently probes $100, $150, $200 and $225
of gross notional before fees. These are comparisons, not portfolio
allocations or entry approvals. The $500 account, $50 reserve, $425 breaker
and 0.000207247 BTC owner floor stay fixed. No owner inventory is available
to the model. The audit models USD charges and assumes both legs fill. It
does not model base-asset debits, fill probability, price improvement,
assignment, collateral or account eligibility.

For target T, unit price P and step L, compute Q = floor(T / (P × L)) × L.
The rounded notional N = Q × P leaves rounding dust T − N. A zero quantity
gives `NO_WHOLE_LOT`. A positive N below the supplied minimum gives
`BELOW_MINIMUM`. Both return null maker and taker results. Dust measures
only the lot remainder, even for a blocked row.

For a `MODELED` row compare maker on both sides with taker on both sides.
Both pay one fixed full spread on entry notional to isolate the fee tier.
Let r be the selected bps rate divided by 10,000 and F the contract fee
times contracts per unit times Q. At an unchanged mark, fees are 2(Nr + F)
and total cost C includes N × spread_bps / 10,000. For gross return g, the
exit fee increases by Ngr. Solving Ng(1 − r) = C gives the breakeven move
in bps as 10,000 × C / (N × (1 − r)).

JSON schema `gelt.execsim.tier3_fee_audit.v1` echoes each profile and
returns exact decimal strings for `total_cost_usd` and
`net_return_basis_usd` (N × (1 − r)). Only `breakeven_bps` rounds for
display, to 12 decimal places. For crypto-a, $225 rounds to 0.0022 units,
or $220 plus $5 dust. Maker costs $0.528 and breaks even at
24.024024024024 bps. Taker costs $1.188 and needs 54.135338345865 bps.

## Changed files

- `internal/execsim/tier3_fee_audit.go` implements the Layer 2 model using the standard library and `internal/money`.
- `internal/execsim/tier3_fee_audit_test.go` checks fees, threshold arithmetic, rounding, minimums and refusal paths.
- `cmd/gelt-execsim/main.go` dispatches the command and extends usage.
- `cmd/gelt-execsim/tier3_fee_audit_cmd.go` validates the local schedule and renders both formats.
- `cmd/gelt-execsim/tier3_fee_audit_cmd_test.go` exercises the command with synthetic profiles and invalid inputs.
- `docs/specs/FLEET-875.md` records the assumptions, example and verification.

## Verification

On Linux with Go 1.26.12 and GOMAXPROCS=2,
`go test -p 2 -count=1 -race -run '^TestTier3FeeAudit' -v ./internal/execsim/... ./cmd/gelt-execsim/...`
passed all five tests before the ETF validation correction. The package output was
`ok gelt/internal/execsim 1.047s` and `ok gelt/cmd/gelt-execsim 1.073s`.
