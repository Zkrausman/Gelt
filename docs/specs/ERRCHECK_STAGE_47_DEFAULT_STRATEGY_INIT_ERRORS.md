---
type: Specification
title: Errcheck burn-down stage 47 default strategy initialization errors
timestamp: 2026-12-10T00:00:00Z
status: implemented-pending-review
execution_enabled: false
---

# Errcheck burn-down stage 47 default strategy initialization errors

## Behavior

`DefaultCatalog` checks every built-in strategy initialization result. It
registers strategies only after all initializers succeed. If any initialization
fails, it logs the failure and returns an empty catalog so an invalid or
partially initialized strategy cannot be evaluated.

## Decision and scope

This closes one `errcheck` finding in `pkg/strategies/registry.go`. A failed
strategy initialization was previously ignored after all strategies were
registered; the resulting catalog could expose that partially initialized
strategy to evaluation. The all-or-nothing behavior keeps the existing factory
API and preserves the former name-sorted initialization order. Tests use
synthetic strategy doubles and do not call providers, brokers, order paths, or
M18.

## Verification

- `go test -p 1 ./pkg/strategies -run '^(TestInitAndRegisterDefaultStrategiesInitErrorLeavesRegistryEmpty|TestInitAndRegisterDefaultStrategiesRegistersAfterSuccessfulInitialization|TestStrategyCatalog)$' -count=1` — passed (`ok gelt/pkg/strategies 0.003s`).
- `golangci-lint v2.15.0 run --enable-only errcheck
  --max-issues-per-linter=0 --max-same-issues=0 ./pkg/strategies` — 0 issues.
- `git diff --check origin/master` — passed.
- Exact-head hosted CI, independent functional review, and adversarial review
  are required before merge.
- No full local lint, race, fuzz, build, or vulnerability scan is run under the
  current verification constraint.

## Changed files

- `pkg/strategies/registry.go`
- `pkg/strategies/registry_init_test.go`
- `docs/specs/ERRCHECK_STAGE_47_DEFAULT_STRATEGY_INIT_ERRORS.md`
