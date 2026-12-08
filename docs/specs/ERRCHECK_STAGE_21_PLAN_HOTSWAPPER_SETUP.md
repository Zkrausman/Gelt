---
type: Specification
title: Errcheck burn-down stage 21 plan hot-swapper test setup
timestamp: 2026-12-08T00:00:00Z
status: implemented
execution_enabled: false
---

# Errcheck burn-down stage 21 plan hot-swapper test setup

## Behavior

`TestPlanHotSwapper_AlertOnlyMode` now fails immediately if it cannot activate
the initial plan used to verify that alert-only mode does not mutate active
plan state. Existing promotion assertions remain unchanged.

## Decision and scope

The pinned golangci-lint v2.15.0 uncapped errcheck scan on master
`8d43e520c3fa42d228792e4e0c71da69558acba1` reported an unchecked
`PlanRegistry.SetActive` result in `pkg/plans/promoter_test.go`. This follows
the patch-only errcheck requirement in `AGENTS.md` (2026-07-27). The alert-only
non-mutation case is part of the existing `SPEC_ZAR-85_Dynamic_Mid_Day_Promotion_Plan_Hot_Swapper.md`
test contract; `ZAR-196.md` (2026-12-08) further constrains legacy
`PlanHotSwapper` behavior to avoid automatic promotion. Stage 17's promotion
fixture update (2026-12-08) applied the same fail-fast setup rule in
`pkg/shadow/promotion_engine_test.go`. No product decision is changed or
superseded; no production code or promotion behavior changes.

## Changed files

- `pkg/plans/promoter_test.go`: check initial active-plan setup.
- `docs/specs/ERRCHECK_STAGE_21_PLAN_HOTSWAPPER_SETUP.md`: scope and delivery
  evidence.

## Verification

On implementation candidate `97d09ac` with Go 1.26.8, focused
`go test ./pkg/plans`, `go test ./...`, `go test -race ./...`, `go build ./...`,
and `go vet ./...` passed. The four bounded pricing/risk fuzz targets
(`FuzzCalculateGreeksInvariants`, `FuzzVerticalSpreadPayoffBounds`,
`FuzzIronCondorPayoffBounds`, and `FuzzPortfolioRiskDescriptiveLimits`) each
passed with a 3-second bound. Pinned golangci-lint v2.15.0 patch-only lint
reports 0 issues. The uncapped errcheck inventory
(`--max-issues-per-linter=0 --max-same-issues=0`) drops from 93 findings at
the exact base to 92 on the candidate. `git diff --check` passes.

Pinned govulncheck v1.10.0 on Go 1.26.8 exits 3 with 12 reachable standard
library advisories fixed in Go 1.26.11, plus 2 imported-package and 40 module
advisories reported as not called. CI uses Go 1.26.11 and remains authoritative
for the exact source. No dependencies, lint settings, hooks, credentials,
`go.mod`, `go.sum`, or production files are changed. Exact-source CI and fresh
final reviews remain delivery gates.

## Evidence gaps

No unresolved correctness evidence gap is known. The installed Go version is
1.26.8 while CI pins Go 1.26.11; hosted exact-source CI remains authoritative
for the pinned vulnerability check.
