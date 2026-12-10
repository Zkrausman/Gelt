---
type: Specification
title: Offline Go dead-code audit
status: implemented
timestamp: 2026-12-10T00:00:00Z
---

# Scope and method

Audit unreferenced Go declarations across `pkg/...` and `cmd/gelt/...` at base
`b3934610ac074b928693eeb6f54315f9678f5d73`. Use the repository-pinned
golangci-lint `unused` analyzer, then confirm each candidate's full-repository
references and runtime role before removal. The audit does not alter `v2/`,
`cmd/gelt/` dispatch, provider code, or risk safeguards.

# Findings and disposition

The first analyzer run reported ten unused declarations and no findings under
`cmd/gelt/`:

| Candidate | Disposition | Evidence and scope |
| --- | --- | --- |
| `pkg/backtest.executionScenarioRateDenominator` | Removed | Only its declaration existed; repository-wide search found no references. |
| `pkg/plans.mockFeatureProvider` and its `Fetch` method | Removed | The package-local test mock had no references in `pkg/plans`; a separate identical mock remains in `pkg/strategies`, where strategy tests use it. |
| `pkg/shadow.syncTelemetry` | Removed | No callers; it only discarded the filename from `writeTelemetry`. The active `publishCycle` path still calls `writeTelemetry` directly. |
| `pkg/shadow.emaOf`, `rsiOf`, and `vwapOf` | Removed | No callers in source or tests; these private inline indicators had no runtime path. |
| `pkg/shadow.getInitialBalance` | Removed | No callers. The distinct `PromotionEvaluator.getInitialBalance` validation method remains in use. |
| `Daemon.spawnOrchestratorBridge` and `stopOrchestratorBridge` | Removed in M37 follow-up | No source or test callers remained. The disabled auto-spawn setting, warning, and compatibility status field remain unchanged. |

After the original removals, the same `unused` scan reported only the two
deferred daemon methods. The M37 follow-up removed those unreferenced helpers
after confirming no code or test callers remained. Their compatibility flag,
disabled-by-default behavior, warning, and status field remain unchanged; see
the [M37 completion report](M37-dead-code-cleanup.md). The generic `cmd/gelt`
command dispatch and every subcommand were not edited. No `v2/` files changed.

# Changed files

- `pkg/backtest/causal_execution_scenario.go`
- `pkg/plans/mock_test.go` (deleted)
- `pkg/shadow/daemon.go`
- `pkg/shadow/ensemble.go`
- `pkg/shadow/get_initial_balance.go` (deleted)
- `docs/specs/zar-54-daemon-background-service.md`
- `docs/specs/ZAR-98.md`
- `docs/specs/Offline-Dead-Code-Audit.md`

# Verification

Pinned unused-code scan:

```text
go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0 run --enable-only=unused ./pkg/... ./cmd/gelt/...
```

The pre-change run found the ten entries above. The post-original-audit run
found only `Daemon.spawnOrchestratorBridge` and
`Daemon.stopOrchestratorBridge`; the M37 follow-up removed them after confirming
no code or test callers. Repository-wide Go tests, race tests, build, vet,
independent review, and exact-head hosted CI are required before merge. The M37
focused test result is recorded in the [M37 completion report](M37-dead-code-cleanup.md);
the pull request tracks exact-head hosted CI and post-merge master verification.
