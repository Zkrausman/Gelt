---
ticket: FLEET-949
issue: https://github.com/Zkrausman/Gelt/issues/908
base: 4a76abe266e114639e68e3ebcf6dfad038b2f51b
scope: Tier 1 offline synthetic small-account gap stress
tier3_locked: true
holdout_accessed: false
---

# Measure the buffer above the $425 breaker

Run `gelt-lifecycle -breaker-stress fixture.json` for one synthetic
snapshot. The command reads a local file and writes one JSON report.
A valid breach is a successful measurement. Invalid input exits nonzero
with the usual lifecycle error log and no report. The command never
changes a halt, lifecycle state, strategy, position or order.

## Example

```json
{
  "schema": "gelt.synthetic.breaker_stress.v1",
  "tier3_locked": true,
  "settled_cash_usd": "50",
  "pending_receivables_usd": "4",
  "etf_mark_usd": "225",
  "crypto_strategy_usd": "225",
  "owner_btc": "0.000207247",
  "total_btc": "0.005207247",
  "etf_gap": {"pct": "-10"},
  "crypto_gap": {"bps": "-2500"}
}
```

The ETF falls to $202.50 and the strategy crypto sleeve falls to $168.75.
Adding $50 of settled cash gives $421.25, which is $3.75 below the
breaker. The report shows `distance_to_breaker_usd` of `"-3.75"`,
`distance_to_breaker_bps` of `"-75"` and `breaker_breached` true.
Counting the $4 pending would put equity above $425, so
`pending_would_mask_breach` is true. Those funds remain excluded.

## Calculation and limits

- Apply each gap to its own pre-gap strategy mark. Supply exactly one
  signed downside shock per sleeve, either `pct` in [−100, 0] or `bps`
  in [−10000, 0]. Fractional shocks are valid. Multiply by one plus
  the shock divided by 100 or 10000 respectively.
- Post-gap equity sums settled cash and both shocked marks. At or below
  $425 the breaker is breached. Signed distance is equity minus $425.
  Express it in basis points of the fixed $500 opening reference by
  multiplying by 10000 and dividing by 500. The snapshot may already
  have gains or losses. No intermediate rounding occurs.
- The crypto mark represents strategy BTC alone. Reserve the entire
  supplied owner quantity, require at least 0.000207247 BTC and require
  total BTC to cover it. Only the residual is strategy BTC. Reject a
  positive crypto mark when the residual is zero. Price shocks leave the
  quantities unchanged. This snapshot cannot independently verify the
  supplied mark or settlement history.
- Use nonnegative plain decimal strings for cash, claims, marks and BTC.
  Decimal strings are bounded to 128 characters. All shown fields are
  required exactly once. Unknown fields, including attempts to add
  pending cash or override computed equity, fail. Tier 3 must stay locked.
- Supply a regular single-link `.json` file of at most 16 KiB. Reject
  traversal, symlinks and sealed holdout markers in the supplied path
  or its absolute form before reading the fixture.

## Changed files and evidence

- `pkg/risk/small_account_ruin.go` implements the exact calculation with
  `internal/money`. `pkg/risk/small_account_ruin_test.go` checks both
  units, total loss, each gap separately and together, owner segregation,
  pending claims and thresholds down to $0.000000000000000001.
- `cmd/gelt-lifecycle/main.go` dispatches the standalone mode to
  `cmd/gelt-lifecycle/breaker_stress_cmd.go`. The tests in
  `cmd/gelt-lifecycle/breaker_stress_cmd_test.go` cover the four example
  scenarios, invalid inputs, mixed flags, unsafe paths and output errors.
- `docs/specs/FLEET-949.md` documents the synthetic contract and example.

Reproduce from the checkout root with Go 1.26.12. The PR records the
reviewed revisions, local results and hosted checks.

```sh
go test -p 2 -count=1 ./pkg/risk ./cmd/gelt-lifecycle
go test -race -p 2 -count=1 ./pkg/risk ./cmd/gelt-lifecycle
python3 scripts/diff_guard.py 4a76abe266e114639e68e3ebcf6dfad038b2f51b HEAD
```
