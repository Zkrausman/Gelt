---
ticket: FLEET-930
issue: 864
base: fb71298dae8c9cff21c5ddc62e53abe15c1f688c
tier: 1
tier3_locked: true
evidence: synthetic
status: NOT_QUALIFIED
holdout_materialized: false
---

# Synthetic TAF rounding audit

Run `gelt-barbell-paper --audit-taf-rounding exit.json` with one private
local JSON file (0600 in a trusted 0700 directory). The audit treats the
fills as the complete population for a single ETF sale on one synthetic
day. It never consults an account, a fee schedule, the clock or a network.
The rate and grouping below are invented test inputs. The result makes no
claim about actual charges or regulatory policy.

## Reproduce the split exit

Use this field order. The canonical JSON reader permits whitespace.
Decimal inputs are positive strings with at most nine fractional digits.
The USD rate per share must be below one cent.

```json
{
  "schema":"gelt.synthetic.taf_rounding.v1",
  "tier3_locked":true,"reserve_cash":"50.00","breaker_usd":"425.00",
  "owner_btc_floor":"0.000207247","symbol":"GLD","side":"sell",
  "fills":[
    {"fill_id":"f1","shares":"1.125","price_usd":"100.00"},
    {"fill_id":"f2","shares":"1.125","price_usd":"100.00"}
  ],
  "fee_provenance":{
    "trade_date":"2024-06-12","rate_usd_per_share":"0.0002",
    "grouping":"per_trade","rounding":"ceil_cent",
    "assignments":[
      {"fill_id":"f1","trade_id":"t1"},
      {"fill_id":"f2","trade_id":"t2"}
    ]
  }
}
```

The two fills total 2.25 shares and $225.00. Each trade incurs an
unrounded $0.000225 in this fixture. The report shows both calculations
and selects only the declared grouping.

| Grouping | Cent ceiling applied to | Synthetic fee |
| --- | --- | ---: |
| `per_trade` | Each of two distinct trades | $0.02 |
| `eod_aggregate` | The day's $0.00045 total | $0.01 |

The difference is $0.01 × 10,000 / $225.00, displayed as 0.4444 bps.
Only the final basis-point display rounds to four places. Exact-cent fees
stay unchanged. If both fills share `t1`, both modes yield $0.01. The
audit still requires explicit provenance when the amounts agree.

## Failure behavior

Each fill ID must be unique and assigned exactly once to a trade ID.
The audit groups by identity even if related fills are separated or the
assignments arrive in another order. A missing day, invalid rate, unknown
grouping, unsupported rounding rule, ambiguous assignment or duplicate
metadata key produces `HOLD_MISSING_FEE_PROVENANCE` with no comparison
or selected fee. The CLI prints this JSON hold and exits nonzero. Invalid
exit economics, changed safety constants or malformed JSON fail without
a report. The diagnostic never plans an order or changes risk state.

## Files and verification

- `internal/barbellpaper/taf_rounding.go` computes the exact trade and day
  totals using `internal/money`. Its companion `taf_rounding_test.go`
  checks fragmented trades, cent boundaries and ambiguous provenance.
- `cmd/gelt-barbell-paper/main.go` dispatches to `taf_rounding_cmd.go`
  before other modes. `taf_rounding_cmd_test.go` checks the complete JSON
  for both modes, hold behavior and isolation from transport and journals.
- `docs/specs/FLEET-930.md` records the fixture and expected results.

From the checkout root, with the shared test lock and process umask 0022,
run the scoped race suite and then check the committed patch.

```sh
go test -race -p 2 -exec 'env -u GOTMPDIR' ./internal/barbellpaper/... ./cmd/gelt-barbell-paper/...
python3 scripts/diff_guard.py "$(git merge-base origin/master HEAD)" HEAD
```
