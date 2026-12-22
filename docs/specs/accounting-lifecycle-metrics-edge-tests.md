---
ticket: FLEET-608
base: 1ab4050dfcd81ab7474caa2cf6b4e224709175d4
scope: offline synthetic tests
activation: false
---

# Accounting, lifecycle and metrics edge tests

- `internal/accounting/edge_test.go` checks an empty ledger at a zero mark,
  timestamp ties, a one-nanosecond reversal, repeated IDs after disposal
  and zero quantity. Each one-unit sale consumes exactly $31/3 of basis.
  Net proceeds of $14, $9 and $11 leave $3 realized and no open basis.
  Each prefix reconciles at a fixed $15 mark.
- `internal/lifecycle/edge_test.go` checks equality at the drawdown and
  drift limits, demotion just over the drawdown limit and a second breach
  interrupting recovery. Two new clean bars restore shadow status. The next
  passing bar restores simulated allocation. Independent temporary histories
  produce byte-identical weekly digests. Empty and single-strategy allocations
  conserve cash plus weight exactly, including sub-unit remainders.
- `internal/metrics/edge_test.go` uses an in-process response recorder.
  It distinguishes an unpublished exporter (503) from a published empty
  snapshot and checks exact OpenMetrics samples as a counter increases
  past 2^53 and a gauge falls to zero.

## Exporter contract

The exporter accepts only fixed feed aliases and numeric book slots.
Quotes, backslashes and newlines in an alias cause rejection before
rendering. The previous export must stay byte-identical. There is no
free-form label escaping API. The producer owns monotonicity between
restarts. The exporter renders each supplied cumulative value.

## Verification

The three test files and this note are the complete change.

On Linux with Go 1.26.12,
`go test -p 2 -race -count=1 ./internal/accounting/... ./internal/lifecycle/... ./internal/metrics/...`
passed in 1.029s, 5.287s and 1.016s respectively. Repeating with
`-v -run '^TestEdge'` confirmed seven new top-level tests (two accounting,
two lifecycle and three metrics) and eight named subtests passed.

`go test -p 2 -count=1 -v ./test/archcheck/...` passed with M1, W and 17
all zero. Reachability stayed at 35/47 with 12 existing islands and none added.
