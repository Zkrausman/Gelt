---
type: Specification
title: Errcheck burn-down stage 23 version pipe cleanup
timestamp: 2026-12-08T00:00:00Z
status: implemented
execution_enabled: false
---

# Errcheck burn-down stage 23 version pipe cleanup

## Behavior

`TestVersionCommandMainBrokenPipes` reports any error when closing its
test-owned pipe writer during cleanup. The actual child SIGPIPE checks and
version-command behavior are unchanged.

## Decision and scope

Pinned golangci-lint v2.15.0 on master
`317fc94efb70dc5584d0e0d4a4489cbf4d3fe560` found the unchecked deferred
`writer.Close` in `cmd/gelt/version_command_linux_test.go`. This follows the
patch-only errcheck policy in `AGENTS.md` (2026-07-27). The test's purpose and
acceptance are documented in `Version-Command-Output.md` (2026-11-16): it
checks actual child SIGPIPE status for owned stdout/diagnostic pipes without
changing process signal policy. The cleanup error is reported from the test's
own goroutine as its subtest exits. No production code, output or signal
handling changes, and no earlier decision is superseded.

## Changed files

- `cmd/gelt/version_command_linux_test.go`: report deferred pipe writer close
  failures.
- `docs/specs/ERRCHECK_STAGE_23_VERSION_PIPE_CLEANUP.md`: scope and delivery
  evidence.

## Verification

On implementation candidate `6933091` based on master
`317fc94efb70dc5584d0e0d4a4489cbf4d3fe560`, with Go 1.26.8, focused
`go test ./cmd/gelt -run TestVersionCommandMainBrokenPipes -count=1`,
`go test ./...`, `go test -race ./...`, `go build ./...`, and `go vet ./...`
passed. The four bounded pricing/risk fuzz targets
(`FuzzCalculateGreeksInvariants`, `FuzzVerticalSpreadPayoffBounds`,
`FuzzIronCondorPayoffBounds`, and `FuzzPortfolioRiskDescriptiveLimits`) passed
with 3-second bounds. The portfolio-risk fuzz target timed out at its 3-second
boundary once without a failing input, then passed on an unchanged rerun.
Pinned golangci-lint v2.15.0 patch-only lint reports 0 issues. The uncapped
errcheck inventory (`--max-issues-per-linter=0 --max-same-issues=0`) drops
from 90 findings on the exact base to 89 on the candidate. `git diff --check`
passes.

Pinned govulncheck v1.10.0 on Go 1.26.8 exits 3 with 12 reachable standard
library advisories fixed in Go 1.26.11, plus 2 imported-package and 40 module
advisories reported as not called. CI uses Go 1.26.11 and remains authoritative
for the exact source. No dependencies, hooks, lint configuration, `go.mod`,
or `go.sum` change. Exact-source CI and fresh final reviews remain delivery
gates.

## Evidence gaps

No unresolved correctness evidence gap is known. Local Go is 1.26.8 while CI
pins Go 1.26.11; hosted exact-source CI remains authoritative for
govulncheck.
