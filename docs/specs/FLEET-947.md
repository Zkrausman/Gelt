---
ticket: FLEET-947
issue: https://github.com/Zkrausman/Gelt/issues/903
scope: Tier 1 synthetic ETF settlement calendar
tier3_locked: true
holdout_accessed: false
---

# Separate ETF trading and settlement dates

In `internal/guard/t1_gfv_guard.go`, `AuditT1` accepts an optional
`T1Fixture.SettlementOnlyHolidays` list. New York weekends and required
`NYSEHolidays` close both calendars. Settlement-only dates allow ETF
trading but delay maturity until the next open settlement date. Both
lists use YYYY-MM-DD. Invalid dates, duplicates and overlaps invalidate
the entire fixture. Omitting the new list or supplying an empty list
preserves the original calculation.

The dates come from the caller. This synthetic model makes no claim
about broker calendars or legal eligibility. The Go fixture gains the
option. The existing `gelt-execsim` JSON schema is unchanged.

## Evidence

`internal/guard/t1_gfv_guard_test.go` starts with $160, buys and sells
$100 on Friday October 11, 2024, and supplies October 14 as a settlement
closure. Monday's $100 purchase uses $60 settled and $40 from Friday.
The Monday resale produces one GFV linked to Friday's sale. At New York
midnight on Tuesday October 15, Friday's remaining $60 and Monday's $100
mature together. The historical finding remains.

With $200 opening cash the Monday purchase is fully settled and the
resale produces no finding. Without the closure, Friday's proceeds
mature on Monday. Tests also combine consecutive closures across the
two lists and reject malformed or repeated dates.

This record is `docs/specs/FLEET-947.md`. Verify both packages with
`go test` and `go test -race` on `./internal/guard ./cmd/gelt-execsim`,
then run `python3 scripts/diff_guard.py BASE HEAD` on the committed diff.
The PR records the exact revisions and check results.
