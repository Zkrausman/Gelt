---
ticket: FLEET-876
issue: https://github.com/Zkrausman/Gelt/issues/761
base: e8f111d1a75277075652fc3c71a4b065768454dc
tier: 1
evidence: synthetic
tier3_locked: true
options_live_unlock_usd: "2500.00"
route: ROUTE_SHADOW_ONLY
qualification: NOT_QUALIFIED
holdout_accessed: false
---

# Multi-session indicative spread calibration

```sh
gelt-shadow-fleet options-calibration-trend --snapshots-dir "$fixtures" \
  --out "$reports/trend.json" --md "$reports/trend.md"
```

The command writes JSON to stdout. Both file destinations are optional,
private, new files outside the input tree. Each publishes independently,
JSON first. Use clean absolute paths and owned 0700 directories outside
repositories. This offline report has no collection, account, order,
replay or qualification side effects. Indicative quotes cannot establish
OPRA coverage, executable prices or fills.

## Inputs and ordering

Use two or more distinct UTC dates of synthetic [corpus](FLEET-753.md)
captures. Each single-link 0600 `<sha256>.json` contains the canonical
compact object with `utc_date`, `feed` set to `indicative`, and `quotes`
in strictly ascending OCC symbol order. Quote fields are `symbol`, `bid`,
`ask` and `timestamp` strings. The capture clock defaults to midnight UTC.
For intraday fixtures supply `--observed-at-file` with the existing
one-to-one `<sha256>.json=<UTC RFC3339Nano>` mapping outside the directory.
Neither directory enumeration nor digest order defines chronology.

Order by capture time and require strictly increasing instants. Reject
duplicate captures or symbols, malformed bytes, symlinks, nonpositive
asks, negative bids, crossed prices, future quotes, prior-day quotes and
ages over 15 minutes. Validate even exit-only rows. All captures from
one UTC date form one session. Gaps have no synthetic observations.
`--close-dte` defaults to 2 and accepts 2 through 44. Only 14–45 calendar
DTE strictly above that threshold can enter calibration. This preserves
the flatten boundary without simulating positions.

## Reading gelt.options.calibration-trend.v1

Each chronological `sessions` entry gives `utc_date`, `captures`,
`window_start` and nine `rows` for IBIT, QQQ and SPY crossed with
`dte_bucket` values 14-21, 22-35 and 36-45. Each row has `session` and
`rolling` statistics. The latter pool individual observations across up to
five observed sessions ending on that date, including empty cells. No
lookahead or averaging of session quantiles.

- The [single-pass calibration](FLEET-860.md) supplies `samples`,
  `median_spread_drag_bps` and nearest-rank `p90_spread_drag_bps` for
  positive bids, using 10000 × (ask − bid) / ask. Wide quotes remain in
  this distribution. Divide `rejected_zero_bid` and `rejected_wide_spread`
  separately by samples plus zero bids for `zero_bid_rate` and
  `wide_spread_rate`. Width above $0.50 or 25% of ask counts once.
- `shadow_viable` means at least one spread-only candidate survived.
  Require two usable legs within one capture, root, right and expiry.
  Per share, `natural_debit_usd` D is long ask minus short bid, positive,
  at most $2.50 and strictly below strike distance. `natural_close_usd`
  C is long bid minus short ask. The smallest D − C is the optimistic
  `min_underlying_move_usd` bound, assuming dollar-for-dollar favorable
  appreciation. Keep the first tie and its own D and C.
- The tape has no spot. `min_move_pct_of_natural_debit` expresses that
  same minimum as 100 × (D − C) / D. This measures spread cost relative
  to entry premium. It cannot estimate an underlying percentage return.
  Fees, contract verification and future changes in quotes remain outside
  this bound. All results remain unqualified and shadow-only.
- Missing denominators, distributions and pairs give null metrics.
  Genuine zeros survive. All calculations use exact `money.Decimal` values.
  Only the final JSON and Markdown metrics use `money.WireDecimal`
  strings rounded to 18 decimal places. Counts remain integers.

## Files and verification

- `pkg/options/calibration_trend.go` and `pkg/options/calibration_trend_test.go`
  implement and test the exact window, DTE boundaries and chain isolation.
- `cmd/gelt-shadow-fleet/main.go`, `cmd/gelt-shadow-fleet/options_calibration_trend.go`
  and `cmd/gelt-shadow-fleet/options_calibration_trend_test.go` dispatch,
  validate and exercise both exports. This specification is
  `docs/specs/FLEET-876.md`.

With Go 1.26.12, `go test -p 2 -count=1 -run CalibrationTrend ./pkg/options ./cmd/gelt-shadow-fleet`
passed in 0.003 s and 0.025 s respectively. With the race detector the same
focused packages passed in 1.015 s and 2.123 s. The synthetic SPY CLI case
reports four rolling samples, minimum $0.574 per share and
23.201293451899757478 percent of debit (exactly 28700/1237 before display).
Its second session alone has no candidate.
