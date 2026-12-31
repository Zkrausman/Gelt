---
ticket: FLEET-921
issue: 850
base: 6b536dcc06cc9f6681d67216d3d2566bbd1eb956
tier: 1
tier3_locked: true
evidence: synthetic
status: NOT_QUALIFIED
holdout_materialized: false
---

# Dividend settlement and USD sweep audit

Run `gelt-barbell-paper --audit-dividend-settlement fixture.json` with one
private local fixture (0600 under a trusted 0700 directory). The command
reads only that fixture and writes one deterministic JSON report. A valid
`DEFER` exits successfully. Invalid input fails without a report.
`FUNDED_DRY_RUN` describes cash coverage only. Neither result places orders,
changes a journal, reads account state or grants trading authority.

## Ex-date example

The v1 input uses the following field order. Both arrays are required.
The settled balance excludes the separate reserve and all listed credits.
The owner lot remains outside strategy NAV. All dates are synthetic.

```json
{
  "schema":"gelt.synthetic.dividend_settlement.v1",
  "tier3_locked":true,"breaker_latched":false,"owner_btc":"0.000207247",
  "reserve_cash":"50.00","settled_free_cash":"149.90",
  "symbol":"BIL","shares":"2.25","price_basis":"unadjusted",
  "before_mark":"100.00","ex_mark":"99.60","distribution_per_share":"0.40",
  "ex_date":"2024-01-30","as_of":"2024-02-02",
  "daily_sweep_usd":[],"credits":[]
}
```

The fixture isolates a single ETF distribution with no other price motion.
The price drop must equal the distribution per share. BIL is allowed for
this audit without changing the planner universe. Exact decimal arithmetic
replaces $225.00 of ETF value with $224.10 plus a $0.90 claim. Before and
after NAV are $424.90 including the $50.00 reserve. The $150.00 funding
probe costs $150.75 with the 50 bps fee. The result is `DEFER` with a $0.85
shortfall. Opening NAV at or below $425.00 independently latches the
breaker. Posting $0.90 removes the shortfall and leaves the stop intact.

## Reconciliation

Replace the empty arrays with these fields to exercise both transfers.

```json
"daily_sweep_usd":[{"date":"2024-01-30","usd":"0.005"},{"date":"2024-01-31","usd":"0.005"}],
"credits":[
  {"activity_id":"d1","type":"DIV","confirmed":true,"posted_on":"2024-02-02","symbol":"BIL","period":"2024-01-30","usd":"0.90"},
  {"activity_id":"s1","type":"SWEEP","confirmed":true,"posted_on":"2024-02-01","symbol":"USD","period":"2024-01","usd":"0.01"}
]
```

Each replay starts from opening cash. Within it, identical activity IDs
with identical contents count once. Conflicting reuse, unconfirmed rows,
future postings and overpayments invalidate the whole document. DIV rows
match the ETF and ex-date and may settle in parts. Daily sweep amounts
must be positive and strictly ordered by date from ex-date through as-of.
They increase NAV once. Only a confirmed USD credit matching the exact
monthly sum on or after month-end transfers that sum to cash. The audit
does not infer rounding adjustments. Marks, shares and daily earnings
accept up to nine decimal places. Posted amounts and opening USD balances
require cents. The combined example ends at $150.81 free cash and $424.91
NAV with neither claim outstanding.

## Files and checks

- `internal/barbellpaper/dividend_settlement.go` and
  `internal/barbellpaper/dividend_settlement_test.go` cover exact accounting,
  split credits, identity conflicts, sub-cent accruals and stop boundaries.
- `cmd/gelt-barbell-paper/main.go`, `dividend_audit_cmd.go` and
  `dividend_audit_cmd_test.go` isolate dispatch, verify the JSON report
  and reject mixed modes with a transport and clock that panic on use.
- `docs/specs/FLEET-921.md` records the synthetic contract and examples.

The focused synthetic accounting tests passed with Go 1.26.12. Reproduce
the package and CLI checks from the checkout root with the shared Go test
lock held and a process-local umask of 0022.

```sh
go test -race -p 2 -exec 'env -u GOTMPDIR' ./internal/barbellpaper/... ./cmd/gelt-barbell-paper/...
python3 scripts/diff_guard.py "$(git merge-base origin/master HEAD)" HEAD
```
