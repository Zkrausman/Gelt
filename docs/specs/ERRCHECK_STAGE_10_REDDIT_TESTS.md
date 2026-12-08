---
type: Specification
title: Errcheck burn-down stage 10 Reddit mock tests
timestamp: 2026-12-08T00:00:00Z
status: implemented
execution_enabled: false
---

# Errcheck burn-down stage 10 Reddit mock tests

## Behavior

The two local `httptest` handlers in `pkg/data/reddit_test.go` now report
JSON-encoding and response-write failures through the owning test. An
unsuccessful mock response therefore fails the test instead of being silently
ignored. The mock payloads, routes, polling behavior, and application code are
unchanged.

## Decision and scope

This test-only cleanup follows the pinned `errcheck` policy and patch-only lint
gate in `AGENTS.md` and `docs/specs/Go-Static-Analysis-and-Vulnerability-Checks.md`.
The preceding lint stages exposed that ignored mock-server writes can hide an
incomplete test fixture. Stage 9 applied the same principle to diagnostic test
HTTP responses; this stage confines the change to Reddit's synthetic local
server. These repository decisions date from 2026-12-08 and do not supersede
the configured linter, product behavior, or delivery gates. No external Reddit
or market provider is called.

The dated policy source is `Go-Static-Analysis-and-Vulnerability-Checks.md`
(2026-12-07; pinned tools and patch-only lint gate). The directly related prior
regression record is `ERRCHECK_STAGE_9_HEALTH_DIAGNOSTIC_TESTS.md` (2026-12-08;
test handlers must fail when response encoding or writes fail). Neither source
changes this stage's test-only scope.

## Changed files

- `pkg/data/reddit_test.go`: check both mock JSON encoding results and both
  response-body write results, reporting failures to `testing.T`.
- `docs/specs/ERRCHECK_STAGE_10_REDDIT_TESTS.md`: this scope and verification
  record.

## Verification

- Focused `go test ./pkg/data` passed on the candidate.
- `go test ./...` and `go test -race ./...` passed on the candidate.
- `go build ./...`, `go vet ./...`, and `git diff --check` passed.
- Pinned golangci-lint v2.15.0 with `--new-from-rev=origin/master` reports 0
  new findings. The uncapped errcheck inventory is 136; full default lint
  reports the existing capped 110 findings (50 errcheck, 35 gosec, 25
  exhaustive). No linter configuration changed.
- Pinned govulncheck v1.10.0 run with local Go 1.26.8 reports the known 12
  reachable standard-library advisories fixed in Go 1.26.11, plus 2 imported
  package and 40 required-module advisories that the scanner says are not
  called. The exact-master Go 1.26.11 CI run for base `51ea707` passed this
  gate: <https://github.com/Zkrausman/Gelt/actions/runs/48137122357>.
- Fresh independent and adversarial final reviews report no blocker/high
  findings. The independent reviewer could not rerun commands from its own
  checkout because it was at another SHA; the parent reruns the required suite
  on the complete final source after review. Exact-head and master CI receipts
  are tracked in the delivery PR.
