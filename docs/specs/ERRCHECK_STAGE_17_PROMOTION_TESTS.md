---
type: Specification
title: Errcheck burn-down stage 17 promotion test setup
timestamp: 2026-12-08T00:00:00Z
status: implemented
execution_enabled: false
---

# Errcheck burn-down stage 17 promotion test setup

## Behavior

The two promotion-engine tests use `testing.T.TempDir` for journal fixtures,
write them with owner-only permissions, check journal writes, and fail
immediately if initial plan activation fails.
They continue to exercise the existing alert-only and durable-activation
suppression behavior with synthetic trades and a local `httptest` webhook.
No production promotion, risk, broker, or notification behavior changes.

## Decision and scope

The five ignored results in `pkg/shadow/promotion_engine_test.go` were found
by pinned golangci-lint v2.15.0 on exact master
`f369900696aa854cff25658ccebf9287c59b8f01`. This follows the patch-only
errcheck requirement in `AGENTS.md` (2026-07-27) and the repository's pinned
static-analysis policy (2026-12-07). Stages 13-16 applied the same scoped rule
to test cleanup and setup failures (PRs #190-#193, 2026-12-08). `t.TempDir`
keeps fixture ownership with the test and avoids unchecked manual removal.
No production contract or strategy decision is superseded.

## Changed files

- `pkg/shadow/promotion_engine_test.go`: replace unmanaged temp-file cleanup
  with `t.TempDir`; write journal fixtures with mode `0600`; check both
  journal writes and the active-plan setup result.
- `docs/specs/ERRCHECK_STAGE_17_PROMOTION_TESTS.md`: this scope and delivery
  evidence.

## Verification

On Go 1.26.8, `go test ./...`, `go test -race ./...`, `go build ./...`, and
`go vet ./...` passed. All four bounded pricing/risk fuzz targets passed
(3 seconds each). Pinned golangci-lint v2.15.0 patch-only lint reported 0
issues. The uncapped `pkg/shadow` errcheck scan no longer reports findings in
`promotion_engine_test.go`; six findings in other shadow files remain outside
this slice. `git diff --check` passed, and `go.mod`/`go.sum` are unchanged.

Pinned govulncheck v1.10.0 on local Go 1.26.8 exits 3 with 12 reachable
standard-library advisories fixed in Go 1.26.11, plus 2 imported-package and
40 module advisories it reports as not called. The exact-base CI run on
Go 1.26.11 passed this gate: <https://github.com/Zkrausman/Gelt/actions/runs/48161693908>.
Exact-head CI will be recorded in the delivery PR.

Fresh independent and adversarial delta reviews of the initial candidate
`86d0064` and the owner-only-permission remediation `7ce80c7` reported no
blocker/high findings. The adversarial review recorded a pre-existing test
isolation detail: alert tests use the package-global dispatcher and a fixed
wait; this stage does not change that behavior. Final review of this closeout
spec remains pending.
