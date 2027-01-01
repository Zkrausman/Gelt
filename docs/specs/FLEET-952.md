---
ticket: FLEET-952
issue: https://github.com/Zkrausman/Gelt/issues/917
base: 4a25726fbd51b26f8f60e71f040cb2e225f14521
scope: Tier 1 offline open limit order split adjustment
tier3_locked: true
holdout_accessed: false
---

# Split-adjusted open commitment

Run `gelt-barbell-paper -split-commitment order.json` with a synthetic
fixture. The command reads one private file and prints one JSON report.
It never contacts a broker, reads credentials, submits orders or updates
cash, the breaker, the sleeve budget or the owner's BTC floor.

```json
{
  "schema": "gelt.synthetic.split_commitment.v1",
  "tier3_locked": true,
  "order": {
    "side": "buy",
    "symbol": "GLD",
    "order_date": "2024-04-01",
    "quantity": "1.5",
    "limit_price": "100.00",
    "filled_quantity": "0"
  },
  "split": {
    "numerator": 2,
    "denominator": 1,
    "effective_date": "2024-04-02",
    "evidence_id": "test"
  },
  "post_split_fill": "1"
}
```

Use the field order shown and unique keys. The existing private reader
requires a single-link 0600 regular JSON file up to 4 MiB in a 0700
directory with trusted ancestors. It rejects links, traversal and holdout
paths, including `sealed-holdout-` in any component. The lock must be true.

Supply a buy or sell, an uppercase ticker, real YYYY-MM-DD dates and
plain decimal strings for quantities and price. Both ratio terms are
positive JSON numbers in plain decimal notation. Decimal inputs have a
128-character limit. Price and quantity must be positive. Cumulative
fills must be nonnegative and leave an open balance before the split.

## Commitment and status

- With no split, omit the later fill too. The report is `UNCHANGED`.
- A confirmed split needs an evidence ID and an effective date on or
  after the order date. The fixture asserts confirmation. Missing or
  malformed evidence, invalid ratios and invalid or earlier dates yield
  `HOLD` with a nonzero exit. The original order and commitment remain
  intact, even if a later fill was supplied.
- For `ADJUSTED`, multiply total quantity and prior fills by the ratio
  and divide the limit by it. Only then add the optional incremental
  `post_split_fill` in new shares. Overfills, malformed orders and
  unlocked fixtures fail without a report.

For either side, the unsigned commitment equals unfilled quantity times
limit price. The example preserves $150 as 3 shares at $50, then leaves
$100 after the new fill. Exact sub-cent values and fractional shares
survive. Recurring results use reduced fraction strings. A sell report
does not make proceeds available.

## Changed files and evidence

- `internal/barbellpaper/split_commitment.go` and
  `internal/barbellpaper/split_commitment_test.go` cover the calculation,
  reverse splits, preexisting fills, later fills and invalid evidence.
- `cmd/gelt-barbell-paper/main.go`, `cmd/gelt-barbell-paper/split_commitment_cmd.go`
  and `cmd/gelt-barbell-paper/split_commitment_cmd_test.go` isolate command
  dispatch and check output bytes, path refusals and exit behavior.
- `docs/specs/FLEET-952.md` records the fixture contract and verification.

Both affected packages passed ordinary and race tests. The compiled command
matched 294 independent rational calculations across ratios with terms
1 through 7, three prior fill quantities and two later fill cases.
Repeated runs produced identical bytes for the example, the case
without a later fill and the missing-evidence hold.
