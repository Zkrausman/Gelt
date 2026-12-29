---
ticket: FLEET-831
issue: 673
base: 3c94218177c79e818b0b9e25b6c3df720caeed67
scope: Tier 1 offline indicative options calibration
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
options_live_unlock_usd: "2500.00"
live_allocated: "0.00"
---

# Natural liquidity and DTE calibration

This offline operation measures how many adjacent debit spreads pass a fixed
entry filter and how many scheduled exits can be priced. Indicative quotes
cannot establish executable fills, OPRA coverage or live eligibility. The
report and every cell retain the locks above at all cash levels.

```sh
gelt-shadow-fleet -op options-liquidity-calibration \
  -dir /private/synthetic -observed-at-file /private/inputs/clocks.txt \
  -contract-terms-file /private/inputs/terms.json \
  -roots SPY -spots SPY=101 -cash 500 -fee 0.655 -close-dte 11 \
  -out /private/reports/calibration.json
```

## Inputs and output

Supply one [forward ledger](FLEET-814.md) directory of 2–256 canonical
SHA-256-named snapshots, each at most 8 MiB and together at most 128 MiB.
Provide one `basename=RFC3339Nano` UTC observation per capture for intraday
data. Without the sidecar only midnight UTC quotes are usable. Sort by
observation, validate all records and keep the last per UTC date. Require
at least two consecutive NYSE sessions. The input digest covers every
ordered basename and observation time, including superseded captures.

Every quoted OCC needs an explicit standard entry in the terms object,
including unselected contracts and later observations. An example value is
`{"multiplier":"100","deliverable_shares":"100","adjusted":false}`.
Provide a positive spot for each requested SPY, QQQ or IBIT root.

Use clean absolute paths outside repositories, private 0700 directories and
owned single-link 0600 files. Reject traversal, symlinks, sealed-holdout,
gelt-datalake and .env paths. Keep sidecars and output outside the snapshot
directory. Invalid input produces no report. Publish compact JSON plus LF
atomically to a new 0600 file and emit identical stdout. A quote or funding
hold publishes the locked evidence and exits 1. No collection, credentials,
network, broker operations, services, allocation or spending are involved.

## Grid and accounting

Each cap of 5%, 10% and 15%, in that order, contains inclusive entry bands
14–21, 22–30 and 31–45 calendar days. On the first session consider adjacent
same-expiry, same-right verticals with the long strike nearer spot, a positive
natural debit below strike width and a future safe exit. Compare 100 times
the sum of both ask-minus-bid widths to cap percent times long ask minus
short bid, with equality admitted. Use exact `money.Decimal` throughout.

Each cell independently takes the cheapest passing pair per root, breaking
ties by chain order. Fund one contract per leg in lexical root order within
the lesser of $250 and starting cash, including two entry fees and two
reserved exit fees. Never reenter or replace a leg. Value and close at long
bid less short ask regardless of exit width. Per executed pair, drag equals
50 times the two quoted widths combined. Prices already reflect that cost.
Marks add no fees or drag. Observations show cumulative realized and
unrealized P&L at each DTE through close or first hold. Changes can reflect
the underlying and volatility as well as elapsed time.

Choose close DTE from 2 through 44. Force closure on the last NYSE session
on or before expiry minus that many days. Settle credits before debits.
Missing, stale or invalid held quotes, impossible verticals and unaffordable
closes latch a hold, retain risk and reserves, and leave aggregate unrealized
P&L and equity null. A truncated tape keeps open positions marked.
No inferred settlement or late exit is allowed.

Filter survival divides passing pairs by eligible candidates before funding.
Trade count measures funded entries. Exit survival divides executed exits by
scheduled closes reached, including holds due by then. Both ratios are null
without a denominator. Recurring decimals retain canonical fraction strings.

## Synthetic example and verification

Selected expected fields from the first cell of `TestLiquidityCalibrationCLI`
with both quotes present follow. Entry at $1.50 less $1.00 costs $50.
Exit at $1.80 less $1.05 returns $75 before $2.62 of round-trip fees.

```json
{"spread_cap_pct":5,"entry_dte_min":14,"entry_dte_max":21,"trade_count":1,
 "filter_survival":1,"exit_survival":1,"closed_count":1,
 "natural_spread_drag_usd":13.75,"realized_pnl_usd":22.38,"unrealized_pnl_usd":0}
```

Changed files are `internal/options/liquidity_calibration.go` and its
`_test.go` companion, `cmd/gelt-shadow-fleet/options_liquidity_calibration.go`
and its `_test.go` companion, `cmd/gelt-shadow-fleet/main.go` and this spec.
Linux race tests passed for the options engine, shadow fleet CLI and
architecture checks. Scoped vet also passed. The synthetic CLI tests compare
two independent runs byte for byte, verify the private receipt against stdout
and require a nonzero exit with retained evidence when the short leg vanishes.
The PR records the final lint, diff guard and independent review results.
