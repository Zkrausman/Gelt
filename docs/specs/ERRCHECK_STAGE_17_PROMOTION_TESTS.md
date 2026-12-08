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

The focused `go test ./pkg/shadow` and `go test -race ./pkg/shadow` passed.
The uncapped package errcheck scan no longer reports findings in
`promotion_engine_test.go`; six findings in other shadow files remain outside
this slice. `git diff --check` passed. Full repository verification and
independent delta reviews are pending before delivery.
