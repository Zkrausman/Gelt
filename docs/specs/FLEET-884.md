---
ticket: FLEET-884
issue: https://github.com/Zkrausman/Gelt/issues/775
base: 5f17dea7e7bd0f8f34fae4101fe79255c526a492
tier: 1
evidence: synthetic
tier3_locked: true
shadow_only: true
options_live_unlock_usd: "2500.00"
route: ROUTE_SHADOW_ONLY
qualification: NOT_QUALIFIED
holdout_accessed: false
---

# Natural-price debit vertical simulator

Save the invented example as `spread.json` and run either command.

```sh
gelt-execsim options-spread-sim --fixture spread.json
gelt-execsim options-spread-sim --fixture spread.json --format md
```

JSON is the default. Both formats write only to stdout. The local fixture
reader accepts a single-link regular UTF-8 JSON file up to 16 KiB. It
rejects symlinks, traversal and holdout paths. Missing, duplicate, unknown
and null fields fail without a partial report. Live allocations, additional
legs, unequal quantities and unlock overrides have no accepted fields.
The $2,500 reference grants no allocation or trading authority at any
balance. No accounts, brokers, market data, credentials or orders are used.

## Fixture

```json
{
  "schema":"gelt.synthetic.options_spread.v1","synthetic":true,
  "tier3_locked":true,"shadow_only":true,"options_live_unlock_usd":"2500.00",
  "long_occ":"SPY250221C00100000","short_occ":"SPY250221C00105000",
  "contracts":2,"close_dte":2,
  "commission_per_contract_usd":"0.65","regulatory_per_contract_usd":"0.0275",
  "frames":[
    {"utc_date":"2025-02-07","long_bid":"1.95","long_ask":"2.05","short_bid":"1","short_ask":"1.1"},
    {"utc_date":"2025-02-19","long_bid":"2.4","long_ask":"2.6","short_bid":"1.1","short_ask":"1.2"}
  ]
}
```

Use compact OCC symbols with SPY, QQQ or IBIT root, YYMMDD expiry in
2000–2099, C or P and eight strike digits in thousandths of a dollar.
One positive integer count applies to each standard 100-share leg. Both
legs share the root, expiry and right. Buy the lower call or higher put.
Adjusted deliverables and partial fills are outside this synthetic model.

Supply 2–45 strictly increasing pre-expiry UTC calendar dates. All prices
and fees are nonnegative plain decimal strings with up to nine integer
digits and twelve fractional places. Both bids must be positive. Reject
an ask below bid or a width above $0.50 or 25% of ask, including on exit
and in any later frames. A zero spread is valid. Reject a package with
long ask below short bid or long bid minus short ask above strike distance.
Overlapping markets can produce a negative signed `exit_credit` when
buying back the short costs more than selling the long yields.

Enter on the first frame at 14–45 DTE, strictly above `close_dte` (2–44).
Buy the long at ask and sell the short at bid. The debit must be positive
and strictly below strike distance. On the threshold date sell the long at
bid and buy the short at ask. Report `CLOSE_DTE` and keep validating later
frames without reopening. Close on the final frame if the fixture ends
earlier (`END_OF_FIXTURE`). A gap across the threshold before liquidation
fails the simulation. No missing quote or expiry settlement is inferred.

## Reading the result

`gelt.execsim.options_spread.v1` preserves both symbols, equal contract
count, lock fields, shadow route and unqualified status. `entry_debit` and
`exit_credit` show each leg price per share, date, DTE and total dollars.
Monetary fields are exact base-10 strings. The example pays
(2.05 − 1) × 200 = $210 and receives (2.4 − 1.2) × 200 = $240.
Gross simulated P&L is $30. These prices do not establish executable fills.

Each `fee_stress` row applies its multiplier to commission and regulatory
fees on two legs at entry and two at exit. Multiply fees by contracts
without a share multiplier. The simulated loss bound includes debit,
round-trip fees and any additional cost of closing at a negative credit.
Require every tier to fit the existing $250 synthetic options ceiling.
Maximum profit is strike distance times shares less debit and fees. Net
P&L is gross P&L less fees. All three tiers use the same natural quotes.

| Stress | Commission USD | Regulatory USD | Fees USD | Max loss USD | Max profit USD | Net P&L USD |
|---|---:|---:|---:|---:|---:|---:|
| 1× | 5.20 | 0.22 | 5.42 | 215.42 | 784.58 | 24.58 |
| 2× | 10.40 | 0.44 | 10.84 | 220.84 | 779.16 | 19.16 |
| 3× | 15.60 | 0.66 | 16.26 | 226.26 | 773.74 | 13.74 |

## Files and checks

- `internal/execsim/options_spread_sim.go` and `options_spread_sim_test.go`
  implement and test pricing, risk bounds and forced closes. The engine
  imports only the standard library and `gelt/internal/money`.
- `cmd/gelt-execsim/options_spread_sim_cmd.go`, `options_spread_sim_cmd_test.go`,
  `main.go` and `main_test.go` cover isolated dispatch, strict input and
  deterministic JSON and Markdown. This specification is `docs/specs/FLEET-884.md`.

Go 1.26.12 focused tests with `-count=1 -run OptionsSpread` passed in
0.011 s for the engine and 0.009 s for the command, or 1.038 s and
1.036 s with the race detector. Full race tests passed for
`./internal/execsim/...`, `./cmd/gelt-execsim/...` and `./test/archcheck/...`.
