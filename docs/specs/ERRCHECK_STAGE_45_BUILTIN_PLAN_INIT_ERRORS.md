---
type: Specification
title: Errcheck burn-down stage 45 built-in plan initialization errors
timestamp: 2026-12-10T00:00:00Z
status: implemented-pending-review
execution_enabled: false
---

# Errcheck burn-down stage 45 built-in plan initialization errors

## Behavior

`DefaultPlanSuite` now checks every built-in plan initialization result. It
registers plans only after all initializers succeed. If any initialization or
default activation fails, it logs the error and returns an empty registry, so a
partially initialized plan cannot become active.

## Decision and scope

This closes five `errcheck` findings in `pkg/plans/builtin.go`. Initialization
errors can come from invalid strategy configuration or failed strategy setup;
silently registering those plans could leave runtime evaluation with
partially applied parameters. The all-or-nothing behavior fails closed without
changing the existing `DefaultPlanSuite` API. Tests use in-memory plan doubles
and do not call providers, brokers, or order paths.

## Verification

- `go test -p 1 ./pkg/plans -run '^TestInitAndRegisterBuiltInPlans' -count=1`
  — passed (`ok gelt/pkg/plans 0.003s`).
- `golangci-lint v2.15.0 run --enable-only errcheck
  --max-issues-per-linter=0 --max-same-issues=0 ./pkg/plans` — 0 issues.
- `git diff --check` — passed.
- Exact-head hosted CI, independent functional review, and adversarial review
  are required before merge.
- No full local lint, race, fuzz, build, or vulnerability scan is run under the
  current verification constraint.

## Changed files

- `pkg/plans/builtin.go`
- `pkg/plans/builtin_test.go`
- `docs/specs/ERRCHECK_STAGE_45_BUILTIN_PLAN_INIT_ERRORS.md`
