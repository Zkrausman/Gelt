---
ticket: FLEET-616
base: 8b71c7b9eda1073883590f5f48cf86066a8fcaf7
scope: offline regression tests
activation: false
---

# Plans, data and health boundary tests

Only this note and the three test files below change. The fixtures use temporary
YAML, in-memory SQLite, synthetic points and an in-process HTTP transport.
They require no network, account, service or persistent state.

- `pkg/plans/edge_test.go` checks malformed syntax, invalid weight types and
  unknown strategies. Reusing a name replaces the active registry entry.
  With zero positions the legacy promoter allows an alert only. One position
  blocks even that alert. No case changes the active plan.
- `pkg/data/edge_test.go` checks cached empty results, forced expiry, successful
  refresh and error propagation, reversed ranges and default daily resolution.
  The volume sweep sorts a copy, needs at least 23 hours of positive-mean
  baseline history, and emits only above a 300% increase.
- `pkg/health/edge_test.go` compares complete reports and repeated JSON under
  virtual time. At $100 buying power the account passes. At $99.99, on invalid
  numeric input or on an RPC error only the account check fails. The package
  exposes ordered PASS/FAIL messages, so these supply the text assertions.
  There is no separate aggregate severity or text formatter.

## Verification

```sh
go test -p 2 -count=1 -run '^TestEdge' -json ./pkg/plans ./pkg/data ./pkg/health
go test -p 2 -race -count=1 ./pkg/plans/... ./pkg/data/... ./pkg/health/...
go test -count=1 ./test/archcheck/...
```

All three commands passed. The focused run counted 7 tests and 15 subtests
(plans 3 and 7, data 3 and 4, health 1 and 4). Verbose architecture checks
before and after showed M1=0, W=0, 17=0, M2=5, L=1 and 12 existing islands
with zero additions.
