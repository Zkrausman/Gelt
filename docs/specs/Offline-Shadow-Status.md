---
type: Specification
title: Recorded simulation shadow-status CLI
timestamp: 2026-12-06T00:00:00Z
status: candidate
execution_enabled: false
---

`gelt shadow-status` reads the current canonical shadow journal path without
configuration migration, journal writes, provider calls or market refresh. It
uses the same atomic JSON replay parser as the #129 reader. Unlike the existing
performance leaderboard, it is only a recorded-row view: it does not validate
capital state, claim current pricing, or evaluate admission/promotion.

It lists recorded OPEN identities and P&L, counts OPEN and CLOSED rows, and
summarizes open and closed stored P&L separately. Missing/null P&L, ambiguous
open zero, and closed zero without a positive recorded exit price are unknown.
Totals are unknown unless every row in the group provides a known value; empty
groups have unknown P&L. Missing journal yields no recorded rows, not an account
snapshot. The legacy float64 storage format is retained; no price-based P&L is
inferred. Invalid JSON, unrecognized statuses and ambiguous identities fail
without a success summary.

Changed files: `cmd/gelt/main.go`, `cmd/gelt/offline_help.go`,
`cmd/gelt/shadow_status.go`, `cmd/gelt/shadow_status_test.go`,
`pkg/shadow/recorded_status.go`, and this specification.

Verification: synthetic unit tests exercise recorded values, unknowns, counts,
malformed records, refusal of extra arguments, and journal byte preservation.
On Linux with Go 1.26.1, `go test ./cmd/gelt -run '^TestShadowStatus' -count=1`,
`go test -race ./...`, `go vet ./...`, and `git diff --check` passed.
The final race run completed the CLI package in 58.462 seconds.
Candidate awaits independent review; no operational validation is claimed.
