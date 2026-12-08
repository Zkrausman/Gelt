---
type: implementation specification
title: Errcheck Stage 8 — Execution Scenario JSON Comparisons
date: 2026-12-08
status: implemented
---

# Errcheck Stage 8 — Execution Scenario JSON Comparisons

## Purpose

Make the JSON comparison path in
`TestExecutionZeroRateB2aEquivalence` fail explicitly when a comparison value
cannot be marshaled or decoded into its public JSON fields.

## Scope and constraints

- Test-only change in `pkg/backtest/causal_execution_scenario_test.go`; no
  pricing, execution, accounting, CLI, or production behavior changed.
- The shared `causalJSONFields` helper checks `json.Marshal` and
  `json.Unmarshal`, and rejects a JSON value that is not an object.
- Preserve the existing reference equivalence and every-inherited-field
  comparison, including each cash-flow comparison.

## Decisions and source context

- `docs/specs/TASK_010_Historical_Backtester.md`, section “Declared adverse
  execution-price scenario” dated 2026-11-08, documents zero-rate equivalence
  and the boundary between the declared execution scenario and the unchanged
  prior accounting model. This patch keeps those test invariants unchanged.
- The adjacent test comment states that every inherited accounting field is
  compared by public JSON key. Checking both encode and decode errors makes
  that existing test intent explicit; no model or schema decision is changed.
- `docs/specs/Go-Static-Analysis-and-Vulnerability-Checks.md` records the
  errcheck policy and prior cleanup stages followed here.

## Changed files

- `pkg/backtest/causal_execution_scenario_test.go`
- `docs/specs/ERRCHECK_STAGE_8_EXECUTION_JSON_TESTS.md`

## Verification evidence

On implementation branch `codex/lint-backtest-json-tests`, based on
`origin/master` at `3af24e327508a68620e0ae8126e679c5054138f0`:

- `go test ./pkg/backtest` — passed.
- `go test ./...` — passed.
- `go test -race ./...` — passed.
- `go build ./...` — passed.
- `go vet ./...` — passed.
- `golangci-lint run --new-from-rev=origin/master` — passed, 0 new findings.
- Full uncapped errcheck-only scan with golangci-lint v2.15.0 — 144 findings,
  down from 148 at base (4 fewer). No findings remain in
  `pkg/backtest/causal_execution_scenario_test.go`.
- Full default `golangci-lint run` — exits 1 on the existing capped 110
  findings (50 errcheck, 25 exhaustive, 35 gosec).
- Local govulncheck v1.10.0 on Go 1.26.8 exits 3 with reachable standard-library
  findings fixed in Go 1.26.11; exact Go 1.26.11 CI remains authoritative.
- `git diff --check` — passed.
- Independent/adversarial reviews and hosted exact-head/exact-master CI are
  required closeout gates and will be recorded on the delivery PR.

## Evidence gaps and supersession

The historical backtest specification records the model contract, not evidence
that this synthetic test is a performance or execution qualification. This
patch adds no new market data, model behavior, or qualification claim.
