---
type: Specification
title: Errcheck burn-down stage 24 causal ATR setup
timestamp: 2026-12-08T00:00:00Z
status: implemented
execution_enabled: false
---

# Errcheck burn-down stage 24 causal ATR setup

## Behavior

`TestConfiguredBreakoutATRReadinessOfflineModes` now fails immediately if its
synthetic `BreakoutVolStrategy` cannot initialize. Existing causal, funded,
fee, execution, comparison, and window readiness assertions are unchanged.

## Decision and scope

Pinned golangci-lint v2.15.0 on master
`ac612265caadf271b3430aff00a4a6cbe5373c63` found the unchecked
`Init(nil)` call in `pkg/backtest/causal_atr_readiness_test.go`. This follows
the patch-only errcheck policy in `AGENTS.md` (2026-07-27), and the same
fail-fast test setup convention from `ERRCHECK_STAGE_16_STRATEGY_INIT_TESTS.md`
(2026-12-08). `BreakoutVol-ATR-Readiness.md` and
`TASK_010_Causal_Comparison.md` describe the 20-close readiness contract and
offline synthetic comparison behavior. No evaluator, strategy, cost, or
production behavior changes; no external data, credentials, or providers are
used.

## Changed files

- `pkg/backtest/causal_atr_readiness_test.go`: check strategy initialization.
- `docs/specs/ERRCHECK_STAGE_24_CAUSAL_ATR_SETUP.md`: scope and delivery
  evidence.

## Verification

On candidate `5f1bfb5` with Go 1.26.8, focused `go test ./pkg/backtest`,
`go test ./...`, `go test -race ./...`, `go build ./...`, and `go vet ./...`
passed. The four bounded pricing/risk fuzz targets
(`FuzzCalculateGreeksInvariants`, `FuzzVerticalSpreadPayoffBounds`,
`FuzzIronCondorPayoffBounds`, and `FuzzPortfolioRiskDescriptiveLimits`) each
passed with a 3-second bound. Pinned golangci-lint v2.15.0 patch-only lint
reports 0 issues. The uncapped errcheck inventory
(`--max-issues-per-linter=0 --max-same-issues=0`) drops from 89 findings on
the exact base to 88 on the candidate. `git diff --check` passes.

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
