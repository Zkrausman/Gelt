---
ticket: FLEET-604
base: f0f15fb68d0857d862a0c04fdf3033a93b3facc6
scope: Tier 1 offline notification and SQLite tests
activation: false
---

# Notification and fleet store edge cases

`pkg/notify/redact_edge_test.go` checks seven invented inputs through
`Redact` and the router's temporary JSONL audit. Bearer, both Alpaca
headers, an sk-prefixed marker, URL user information, nested JSON and
multiline fields are replaced in full in both message and strategy ID.
Ordinary multiline text remains unchanged.

An in-process HTTP transport returns `httptest` recorder responses without
opening a listener. With a virtual clock, repeated 503 responses and a
two-second Retry-After produce exactly three POSTs at 0, 2 and 4 seconds.
The body, idempotency key and original 30-second deadline stay fixed.
A 429 beyond the budget, a 403 and a non-idempotent 503 each stop at one
attempt.

`pkg/store/fleet_edge_test.go` uses only temporary fixtures. Opening a
header-only truncated database, non-database bytes or a blank SQLite
`mode=ro` file returns an error and no handle, leaving the bytes unchanged.
A migrated read-only WAL database permits a snapshot and rejects an alert.
Reopening preserves the journal. Importing the clean JSONL export into a
fresh database reproduces the exact book and journal, passes integrity
checks and conserves cash plus basis and marked equity. The same alert
succeeds on the writable copy. Recovery here means restoring a clean
export. No damaged database was repaired.

`OpenFleetStore` accepts SQLite DSNs and defines no symlink rejection
policy. The conditional symlink case was omitted. No path probes or
production changes were made.

## Local evidence

From the pinned checkout, `go test -p 2 -count=1 ./pkg/notify/... ./pkg/store/... ./test/archcheck/...`
passed for notify, store and archcheck.
The same suites with `-race` passed.
Reachability remained 35/47 with 12 existing islands and zero additions.
