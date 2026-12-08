---
type: Specification
title: Errcheck burn-down stage 13 Thneed backend tests
timestamp: 2026-12-08T00:00:00Z
status: implemented
execution_enabled: false
---

# Errcheck burn-down stage 13 Thneed backend tests

## Behavior

The Thneed backend tests now check `Flush` results in the queue-full and
closed-backend cases, and report cleanup failures when flushing the worker or
removing the temporary file in the mkdir-error case. Production telemetry
behavior and test assertions are otherwise unchanged.

## Decision and scope

The four unchecked results were found by golangci-lint v2.15.0 on exact master
`028cdbae3e9412647c7ac09d950d1067752bf513`. This test-only cleanup follows the
pinned patch-only errcheck policy in `AGENTS.md` and
`Go-Static-Analysis-and-Vulnerability-Checks.md` (2026-12-07). Prior Reddit,
regime-matrix, and VWAP test slices established the same policy: make ignored
fixture and setup failures visible to the owning test without changing runtime
behavior. No external data, providers, or orders are used.

## Changed files

- `pkg/telemetry/thneed_backend_test.go`: check worker flush and cleanup errors
  at the four reported sites.
- `docs/specs/ERRCHECK_STAGE_13_THNEED_BACKEND_TESTS.md`: this scope and
  verification record.

## Verification

- Focused `go test ./pkg/telemetry` and `go test -race ./pkg/telemetry`, full
  `go test ./...` and `go test -race ./...`, `go build ./...`, and
  `go vet ./...` passed.
- Pinned golangci-lint v2.15.0 reports 0 errcheck findings in
  `./pkg/telemetry`; patch-only `--new-from-rev=origin/master` reports 0 new
  findings.
- All four repository bounded fuzz commands passed (3s each).
- Pinned govulncheck v1.10.0 on local Go 1.26.8 reports 12 reachable standard
  library advisories fixed in Go 1.26.11, plus 2 imported-package and 40
  required-module advisories it says are not called. Exact-master CI on base
  `028cdba` passed this gate on Go 1.26.11:
  <https://github.com/Zkrausman/Gelt/actions/runs/48148705372>.
- `git diff --check` passed; `go.mod` and `go.sum` are unchanged.
- The initial fresh independent and adversarial reviews of candidate `fadfd94`
  reported no blocker/high findings. The final fresh reviews of this updated
  candidate and the required post-review verification remain pending.
  Exact-head and exact-master CI receipts will be recorded in the delivery PR.
