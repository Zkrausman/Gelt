---
type: Specification
title: Errcheck burn-down stage 46 agent response close errors
timestamp: 2026-12-10T00:00:00Z
status: implemented-pending-review
execution_enabled: false
---

# Errcheck burn-down stage 46 agent response close errors

## Behavior

The Antigravity agent adapter now checks response-body close errors for both
non-200 and successful HTTP responses. When both reading and closing fail, the
returned error preserves both causes. No response is accepted when cleanup
fails.

## Decision and scope

This closes two `errcheck` findings in `pkg/agent/antigravity.go`. The tests use
a synthetic `http.RoundTripper` and bodies that return deterministic read and
close errors; they do not contact the Antigravity service or another provider.
No broker, order, M18, or strategy-runner behavior changes.

## Verification

- `go test -p 1 ./pkg/agent -count=1` — passed (`ok gelt/pkg/agent 0.004s`).
- `golangci-lint v2.15.0 run --enable-only errcheck
  --max-issues-per-linter=0 --max-same-issues=0 ./pkg/agent` — 0 issues.
- `git diff --check origin/master` — passed.
- Exact-head hosted CI, independent functional review, and adversarial review
  are required before merge.
- No full local lint, race, fuzz, build, or vulnerability scan is run under the
  current verification constraint.

## Changed files

- `pkg/agent/antigravity.go`
- `pkg/agent/antigravity_close_test.go`
- `docs/specs/ERRCHECK_STAGE_46_AGENT_RESPONSE_CLOSE_ERRORS.md`
