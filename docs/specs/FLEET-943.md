---
ticket: FLEET-943
issue: https://github.com/Zkrausman/Gelt/issues/895
scope: Tier 1 synthetic ETF cash settlement and GFV audit
tier3_locked: true
holdout_accessed: false
---

# Replay a synthetic ETF cash ledger

Run `gelt-execsim t1-gfv-audit FIXTURE.json` with one local JSON file
of at most 16 KiB. The reader rejects links, traversal, holdout paths
and ambiguous fields. The fixture supplies its own clock and holidays.

```json
{
  "synthetic": true,
  "tier3_locked": true,
  "as_of": "2025-02-14T20:00:00Z",
  "opening_settled_usd": "500",
  "nyse_holidays": ["2025-02-17"],
  "trades": [
    {"id":"a","at":"2025-02-14T14:30:00Z","asset":"ETF","symbol":"AAA","side":"BUY","qty":"1","net_usd":"400"},
    {"id":"s","at":"2025-02-14T15:00:00Z","asset":"ETF","symbol":"AAA","side":"SELL","qty":"1","net_usd":"401","buy_id":"a"},
    {"id":"b","at":"2025-02-14T15:01:00Z","asset":"ETF","symbol":"BBB","side":"BUY","qty":"1","net_usd":"250.01"},
    {"id":"z","at":"2025-02-14T15:02:00Z","asset":"ETF","symbol":"BBB","side":"SELL","qty":"1","net_usd":"260","buy_id":"b"}
  ]
}
```

The second purchase uses $100 settled and $150.01 of sale `s`. Its
Tuesday February 18 settlement skips the weekend and supplied Monday
holiday. Selling lot `b` on Friday produces one GFV finding tied to `s`
and `z`. The report shows $0 settled and $510.99 unsettled, comprising
$250.99 remaining from `s` and $260 from `z`.

## Model boundaries

- Start with nonnegative settled cash and no inventory. Supply plain
  decimal strings for amounts and quantities. Each trade has a positive
  quantity and a positive net USD debit or credit, including any fees.
- Require unique IDs and strictly increasing UTC timestamps ending in Z
  with up to nine fractional digits, through the inclusive as-of instant.
  Use New York dates for ETF business days. Reject weekend and supplied
  holiday ETF trades. The model checks dates only, without intraday hours.
- Spend settled funds first, then debit earlier sale buckets in order.
  Unspent proceeds mature once at the start of the next business date.
  The report preserves original source amounts even after settlement.
- Every ETF sale names a prior purchase by `buy_id` and matches its symbol
  and remaining quantity. Partial sales are allowed. Any disposal of a
  partly or fully tagged lot before its funding settles yields one finding
  listing all pending sources. The original tags apply to the remaining
  shares. Cash and quantity deficits invalidate the entire fixture.
- `CRYPTO_SPOT` rows use an uppercase base symbol followed by `/USD`.
  They share the ID and timestamp checks and appear in
  `excluded_crypto_spot_ids`. They never fund or spend the ETF ledger.
- Exit 0 means the fixture replayed without findings. A GFV returns a JSON
  report and exit 1. Invalid inputs exit 1 without a report. This model
  makes no legal, broker eligibility or account restriction decision.

## Files and verification

`internal/guard/t1_gfv_guard.go` implements the ledger. Its companion
`t1_gfv_guard_test.go` reconciles cash, dated residuals, source tags and
partial disposals. `cmd/gelt-execsim/main.go` dispatches the standalone
command in `t1_gfv_cmd.go`. Importing guard reaches its existing alert
port, so the command binds the standard adapter. The audit sends no alerts
and makes no network calls. `t1_gfv_cmd_test.go` checks the actual entry
point, both exit codes, malformed fixtures and path refusals.
`docs/specs/FLEET-943.md` records the model and worked example.

Run ordinary and race tests for `./internal/guard ./cmd/gelt-execsim`
and `python3 scripts/diff_guard.py BASE HEAD`. The PR records the
committed revisions and check results.
