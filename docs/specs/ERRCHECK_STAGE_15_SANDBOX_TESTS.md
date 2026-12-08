---
type: Specification
title: Errcheck burn-down stage 15 sandbox test cleanup
timestamp: 2026-12-08T00:00:00Z
status: implemented
execution_enabled: false
---

# Errcheck burn-down stage 15 sandbox test cleanup

## Behavior

`TestExecuteSandboxOrder` now checks and reports errors when closing the
test-owned in-memory journal and its query rows. Deferred order remains the
same: query rows close before the journal. Test assertions and production
sandbox behavior are unchanged.

## Decision and scope

The two ignored close errors were found by golangci-lint v2.15.0 on exact
master `d99fdcbe093a579ac076f23a3cf7303544481e56`. This test-only change follows
the pinned patch-only errcheck policy in `AGENTS.md` and
`Go-Static-Analysis-and-Vulnerability-Checks.md` (2026-12-07). `AGENTS.md`
(2026-07-27) keeps offline/synthetic dry-run work in Tier 1. The existing
`ZAR-47-Broker-Sandbox-Integration.md` describes the sandbox's separate local
journal; this test uses an in-memory SQLite journal. This change neither calls
a provider nor alters sandbox or broker behavior; no earlier contract is
superseded.

## Changed files

- `pkg/robinhood/sandbox_test.go`: report close errors from the test-owned
  in-memory database and query rows.
- `docs/specs/ERRCHECK_STAGE_15_SANDBOX_TESTS.md`: this scope and verification
  record.

## Verification

- Focused `go test ./pkg/robinhood` and `go test -race ./pkg/robinhood`, full
  `go test ./...` and `go test -race ./...`, `go build ./...`, and
  `go vet ./...` passed before final review.
- Pinned golangci-lint v2.15.0 patch-only `--new-from-rev=origin/master`
  reports 0 new findings. The package errcheck scan no longer reports findings
  in `sandbox_test.go`; existing findings remain in `mcp.go`.
- All four repository bounded fuzz commands passed (3s each).
- Pinned govulncheck v1.10.0 on local Go 1.26.8 reports 12 reachable standard
  library advisories fixed in Go 1.26.11, plus 2 imported-package and 40
  required-module advisories it says are not called. Exact-master CI on base
  `d99fdcb` passed this gate on Go 1.26.11:
  <https://github.com/Zkrausman/Gelt/actions/runs/48155502405>.
- `git diff --check` passed; `go.mod` and `go.sum` are unchanged.
- Initial fresh independent and adversarial reviews of candidate `8ef6339`
  reported no blocker/high findings. Final fresh reviews of this updated
  candidate and the required post-review verification remain pending.
- Exact-head and exact-master CI receipts will be recorded in the delivery PR.
