---
ticket: FLEET-944
issue: 896
tier: 1
evidence: synthetic
tier3_locked: true
activation: false
---

# Offline $500 replay scorecard

Run `gelt-lifecycle -scorecard fixture.json` to write one JSON scorecard.
Use the same session dates and fee assumptions across strategies. This
command scores supplied synthetic balances only. It reads no historical
tape, uses no broker or exporter and writes no lifecycle state. A breach
is an observation. No score grants execution or promotion authority.

## Synthetic fixture

Use one local, single-link regular `.json` file up to 1 MiB. No path
component may be a symlink, a parent traversal or contain
`sealed-holdout-` in any letter case. Keep the key order shown below.
Whitespace between tokens is optional. Each field is required exactly
once. Unknown fields and trailing data invalidate the fixture.

```json
{
  "schema":"gelt.synthetic.scorecard.v1","tier3_locked":true,"initial_date":"2024-01-02",
  "bars":[
    {"date":"2024-01-02","net_equity_usd":"500","cash_usd":"500","fees_usd":"0","sides_count":0},
    {"date":"2024-01-03","net_equity_usd":"600","cash_usd":"60","fees_usd":"0.125","sides_count":1},
    {"date":"2024-01-04","net_equity_usd":"425","cash_usd":"85","fees_usd":"0.375","sides_count":2},
    {"date":"2024-01-05","net_equity_usd":"450","cash_usd":"45","fees_usd":"0","sides_count":0},
    {"date":"2024-01-08","net_equity_usd":"600","cash_usd":"225","fees_usd":"0.5","sides_count":1}
  ]
}
```

The opening bar must match `initial_date` with $500 of equity, all in
cash, zero fees and zero sides. Supply at least one subsequent close.
Dates are strictly increasing YYYY-MM-DD calendar dates. Each close
represents one session regardless of gaps. Use unsigned plain decimal
strings with up to 18 integer and 18 fractional digits for USD. Cash
cannot exceed equity. Side counts and their sum must fit nonnegative
signed 64-bit integers. Invalid evidence produces no scorecard and the
command exits nonzero with the existing lifecycle error log.

## Calculations

Equity is marked **after fees** with no external deposits or withdrawals.
The caller supplies incremental session fees and executed sides, counting
a buy and a sale as two sides. The scorer never deducts fees a second time.
The opening bar seeds the peak and return base. All totals use subsequent
closes. Monetary and ratio fields are exact strings. Recurring quotients
use reduced fractions. Counts are JSON integers.

| Field | Definition | Example |
| --- | --- | --- |
| `net_return_pct` | 100 × (last net equity − 500) / 500 | 20 |
| `max_drawdown_pct` | Maximum of 100 × (running peak − net equity) / running peak | 175/6 |
| `max_drawdown_sessions` | Longest consecutive run strictly below peak, including an unfinished run. An equal or higher close resets duration. | 2 |
| `calmar_ratio` | Replay-period net return divided by maximum drawdown magnitude, without annualization. Zero drawdown gives JSON null. | 24/35 |
| `total_fees_usd` | Sum of session fees | 1 |
| `fee_drag_bps` | 10,000 × total fees / 500 | 20 |
| `sides_count` | Sum of executed sides | 4 |
| `idle_cash_pct` | 100 × sum of cash / sum of net equity, weighting each close by equity. Zero aggregate equity gives zero. | 20 |
| `breaker_breaches` | Count every close with net equity at or below $425, including consecutive breaches | 1 |

## Files and verification

- `internal/metrics/scorecard.go` and `scorecard_test.go` cover the
  calculations, exact fractional boundaries, negative evidence, missing
  opening data, side-count overflow and date ordering.
- `cmd/gelt-lifecycle/main.go` dispatches the standalone option to
  `scorecard_cmd.go`. Tests in `scorecard_cmd_test.go` check deterministic
  output, zero drawdown, refusals, path isolation and write failures.
- `docs/specs/FLEET-944.md` contains this reproducible example.

Run ordinary and race tests for `./internal/metrics` and
`./cmd/gelt-lifecycle`, then run
`python3 scripts/diff_guard.py "$(git merge-base origin/master HEAD)" HEAD`.
