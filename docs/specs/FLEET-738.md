---
ticket: FLEET-738
title: Park seven legacy packages and ratchet reachability and diff checks
scope: offline builds, architecture tests and diff guard
base: df99cfe0695ca33d6c17bcbd3c73c941b1035558
---

## Build and test scope

All 65 Go files in `internal/aismoke`, `internal/aistage1`, `pkg/agent`,
`pkg/ai`, `pkg/orchestrator`, `pkg/sentiment` and
`pkg/strategies/offlinefixture` require `legacy_parked`. Six preparation
files retain their original constraints. All 27 test files remain in place.
`test/proptest/bars_test.go` uses the pure synthetic bar checker copied into
`test/proptest/spot_bars_helper_test.go` so the fuzz seeds still run by default.

`test/archcheck/graph_test.go` fails on an empty graph or reachability below
94%. The tagged graph went from 48/57 to **48/50 (96.0%)** with zero new
islands and zero new layer inversions. Only `internal/observer` and
`pkg/server/auth` remain unreachable. The wiring manifest has zero entries.

## Diff checks and evidence

`scripts/diff_guard.py` and `scripts/test_diff_guard.py` cover three rules.
`test-sleep` checks added literal sleeps over one second. `prose-grep-test`
checks added literal assertions against Markdown prose. Both accept an
inline `test-budget:` annotation. `loc-crossing` checks new Go and Python
files over 1,000 lines and existing files crossing that threshold, excluding
test data and fixtures. Existing oversized files retain their baseline.

All 27 guard tests, tagged architecture and property tests, build, vet and
lint passed. The full tagged suite failed in 12 packages when the sandbox
denied local sockets for Go HTTP test servers. Verification used a temporary
Go build directory because the requested cache was read-only.
