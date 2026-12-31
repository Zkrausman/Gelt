---
ticket: FLEET-904
issue: 811
base: 6b536dcc06cc9f6681d67216d3d2566bbd1eb956
tier: 1
evidence: synthetic
tier3_locked: true
activation: false
owner_btc_floor: "0.000207247"
holdout_accessed: false
---

# Offline venue migration checklist

Run `gelt-lifecycle -op eval-venue-fee-regression -input synthetic.json`
as a standalone diagnostic. Put `-op` first. The command reads one local
file and emits one JSON decision. A `PASS` exits 0. A `HOLD` exits 1.
Both keep `tier3_locked` true. Invalid arguments and output errors also
fail the command.

The checklist compares invented exit terms for a $500 barbell. It cannot
verify real holdings, market prices, venue rules or settlement. It reads
no account, credentials, policy, journal, clock or network, writes no
lifecycle state and grants no migration, trading or unlock authority.

## Reproduce with synthetic profiles

Build from the checkout root and run with an empty environment.

```sh
work=$(mktemp -d)
go build -o "$work/gelt-lifecycle" ./cmd/gelt-lifecycle
cat > "$work/synthetic.json" <<'JSON'
{
  "schema": "gelt.synthetic.venue_fee_regression.v1",
  "crypto_exit_usd": "10.00",
  "etf_exit_usd": "1.00",
  "current": {
    "tier3_locked": true,
    "owner_btc_floor": "0.000207247",
    "account_drawdown_halt_usd": "425.00",
    "cash_reserve_usd": "50.00",
    "crypto": {"fee_bps":"25","spread_bps":"5","min_order_usd":"10","settlement_days":0},
    "etf": {"fee_bps":"0","spread_bps":"2","min_order_usd":"1","settlement_days":1}
  },
  "candidate": {
    "tier3_locked": true,
    "owner_btc_floor": "0.000207247",
    "account_drawdown_halt_usd": "425.00",
    "cash_reserve_usd": "50.00",
    "crypto": {"fee_bps":"24","spread_bps":"6","min_order_usd":"10","settlement_days":0},
    "etf": {"fee_bps":"1","spread_bps":"0.5","min_order_usd":"1","settlement_days":0}
  }
}
JSON
env -i "$work/gelt-lifecycle" -op eval-venue-fee-regression -input "$work/synthetic.json"
```

Expect `PASS`. Crypto costs $0.03 on either venue. ETF cost falls from
$0.0002 to $0.00015 and settlement improves by one day. Replacing only
`crypto_exit_usd` with `"9.99"` gives `HOLD` with `crypto_stranded_exit`.

## Schema and decision rules

Supply every field exactly once with the spelling shown. Use plain
base-10 strings up to 128 characters for money, BTC and basis points.
Settlement is an unsigned 32-bit JSON integer in business days until
proceeds become available. Zero means same day. A missing or unreadable
file, nonregular file, final symlink, input over 256 KiB, unexpected or
duplicate key, null, wrong type, malformed value or trailing data gives
`invalid_evidence` without partial comparisons.

1. Both profiles must match the four locks exactly, including the
   0.000207247 BTC floor, $425 breaker and $50 cash reserve. Changing
   either profile's constants puts it outside this comparison. Matching
   unsafe values on both sides still fail.
2. Supply one gross sellable order per sleeve after subtracting reserved
   inventory, in-kind fees and quantity rounding. Each exit must be
   positive and at most ($500 − $50) / 2 = $225. Both venues face the
   same order. The checklist never adds cash or reserved BTC to cover dust.
3. Fee and effective spread are nonnegative one-way costs on that gross
   USD amount. Their sum must be below 10,000 bps. Per sleeve, compute
   `drag_usd = exit_usd × (fee_bps + spread_bps) / 10000` exactly. An
   increase in combined drag fails even if the other sleeve improves.
4. Minimum order values are nonnegative. Zero means no minimum.
   The candidate minimum must be at most the supplied residual, the
   current minimum and the protected small500 boundary ($10 crypto,
   $1 ETF). This preserves smaller previously possible exits. A lower
   minimum may rescue inventory already stranded at the current venue.
5. A longer settlement delay fails independently for each sleeve.
   Equal costs, minimum boundaries and settlement times pass.

For valid evidence, `crypto` and `etf` show the common order and both
profiles' exact costs, minimums and settlement delays. Reasons appear
in order of current and candidate lock mismatches, then crypto and ETF
checks for increased drag, stranded exits and settlement delays.

## Files and verification

- `pkg/risk/venue_fee_regression.go` and `pkg/risk/venue_fee_regression_test.go`
  implement and exercise the comparison, locks and strict schema.
- `cmd/gelt-lifecycle/main.go`, `cmd/gelt-lifecycle/venue_fee_gate_cmd.go`
  and `cmd/gelt-lifecycle/venue_fee_gate_cmd_test.go` dispatch the standalone
  command and cover process exits, rejected input and output errors.
- `docs/specs/FLEET-904.md` records the contract and reproduction.

The Go 1.26.12 race tests passed for all three packages below. Coverage
includes a 0.000000000000000001 bps increase, matching unsafe profiles,
full sleeves masking dust, duplicate keys and a subprocess with only
synthetic input. Run the committed diff check from the checkout root.

```sh
go test -race -p 2 ./pkg/risk ./cmd/gelt-lifecycle ./test/archcheck
python3 scripts/diff_guard.py "$(git merge-base origin/master HEAD)" HEAD
```
