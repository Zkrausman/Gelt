---
type: Specification
title: Offline Go dead-code audit
status: implemented
timestamp: 2026-12-07T00:00:00Z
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
| `Daemon.spawnOrchestratorBridge` and `stopOrchestratorBridge` | Deferred | No callers, but they are a dormant subprocess lifecycle path, outside offline cleanup. The existing disabled auto-spawn setting, warning, and compatibility behavior remain unchanged. |

After removals, the same `unused` scan reports only the two deferred daemon
methods. Their process-control code is retained rather than changed by this
offline pass. The generic `cmd/gelt` command dispatch and every subcommand were
not edited. No `v2/` files changed.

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

The pre-change run found the ten entries above. The post-change run found only
`Daemon.spawnOrchestratorBridge` and `Daemon.stopOrchestratorBridge`, explicitly
deferred above. Repository-wide Go tests, race tests, build, vet, independent
review, and exact-head hosted CI are required before merge; their final results
are recorded on the pull request.
