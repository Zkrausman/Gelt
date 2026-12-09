---
type: Specification
title: Errcheck burn-down stage 37 SQL resource cleanup
timestamp: 2026-12-09T00:00:00Z
status: implemented-pending-final-gates
execution_enabled: false
---

# Errcheck burn-down stage 37 SQL resource cleanup

## Behavior

SQLite rows close failures are now returned or logged. `NewStore` also preserves
both the migration error and a database-close error if cleanup fails. Portfolio
rebalancer diagnostics use structured `slog` records.

## Decision and scope

This batch closes three errcheck findings in `pkg/store/sqlite.go` and
`pkg/portfolio/rebalancer.go`. It also adds a deterministic in-memory
rebalancer invariant for realized-PnL weighting, the loss floor, and the
default weight. No broker, order, provider, or strategy-runner behavior
changed.

## Verification

Passed focused checks:

- `go test -p 2 ./pkg/store -run '^(TestNewStore|TestGetDynamicStrategies)$' -count=1`
- `go test -p 2 ./pkg/portfolio -run '^TestRebalancerUpdateWeightsUsesRealizedPnLAndFloor$' -count=1`
- `golangci-lint run --enable-only errcheck ./pkg/store ./pkg/portfolio` (0 issues)
- `git diff --check`

Initial exact-head hosted CI passed for `fc43e6bdff6b399961ce7cb8a67794f6262534e1`
(run 460, Actions run `48373277541`). The independent functional and
adversarial reviews of that head reported no blocker/high findings. This
closeout update changes the head, so fresh final review and hosted CI remain
required before merge.

## Changed files

- `pkg/store/sqlite.go`
- `pkg/portfolio/rebalancer.go`
- `pkg/portfolio/rebalancer_test.go`
- `docs/specs/ERRCHECK_STAGE_37_SQL_RESOURCE_CLEANUP.md`
