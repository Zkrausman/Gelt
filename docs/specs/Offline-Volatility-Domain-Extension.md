---
type: Specification
title: Offline pricing and stress volatility-domain extension
timestamp: 2026-12-07T00:00:00Z
status: implemented
execution_enabled: false
---

# Offline pricing and stress volatility-domain extension

## Scope and behavior

The standalone `pkg/pricing` model now accepts finite annualized decimal
volatility from `0.01` through `5.0` (1% through 500%), inclusive. Its implied
volatility bisection uses the same `[0.01, 5.0]` interval. Existing iteration,
price-residual, vega, and strict endpoint-bracket rules are unchanged.

`ErrModelDomain.Error()` is `outside model domain`. Multi-leg structure pricing
uses the shared pricing bounds. Offline `pkg/risk` scenario stress accepts
caller-supplied IV through `5.0`; with positive time remaining, a valid
additive shock that moves IV outside the pricing domain leaves that scenario
unavailable with the existing reason code. At exact expiration, an IV shock is
ignored because intrinsic value is independent of volatility; Greeks remain
unavailable. Additive IV shock axes remain bounded to `[-1, 1]` and are not
clamped or widened.

The M24 M23-report parser accepts IV diagnostic summaries through `5.0`, in
line with the producer, and rejects higher values. The deterministic M17
fictional-options snapshot was regenerated because widening the implied-
volatility bisection bracket changes a few outputs at small floating-point
precision. No input data or dependency changed.

These numeric limits are API bounds, not accuracy or calibration claims. The
model remains European Black-Scholes with caller-supplied assumptions. This
change adds no market-data, account, recommendation, alert, strategy, or
execution behavior.

## Changed files

- `cmd/options-fixture-generator/main_test.go`
- `docs/specs/Educational-Fictional-Black-Scholes-Demo.md`
- `docs/specs/M22-Offline-Multi-Leg-Option-Payoff-Analytics.md`
- `docs/specs/M23-Offline-Option-Scenario-Stress.md`
- `docs/specs/M24-Payoff-Stress-Grid-View.md`
- `docs/specs/Offline-Volatility-Domain-Extension.md`
- `pkg/pricing/pricing.go`
- `pkg/pricing/pricing_test.go`
- `pkg/pricing/structures_test.go`
- `pkg/risk/README.md`
- `pkg/risk/scenario_stress.go`
- `pkg/risk/scenario_stress_test.go`
- `v2/IMPORT-MANIFEST.json`
- `v2/web/lib/fictional-options.generated.json`
- `v2/web/lib/payoff-stress.test.ts`
- `v2/web/lib/payoff-stress.ts`

## Review evidence before final review

Fresh independent functional and adversarial reviews both found that the
fixture-generator regression test still treated IV above `1.0` as outside the
producer domain. The assertion was updated to the inclusive `5.0` ceiling. Both
fresh delta reviews then reported no blocker or high-severity finding and
confirmed that the test rejects values above `5.0`.

A final functional review requested an explicit exact-expiration qualification:
positive-time shocks outside the IV domain remain unavailable, while an IV
shock at exact expiration is ignored because intrinsic value is IV-independent.
The M23 spec and risk README now state that rule, the code comment names the
ignored IV shock, and the regression asserts the exact intrinsic value and
unavailable Greeks for a 5.0 base IV with a +1.0 shock at expiration. Fresh
functional and adversarial delta reviews both reported no blocker or
high-severity finding.

## Verification evidence before final review

- Go 1.26.1: `go test -race ./...`, `go vet ./...`, `go build ./...`, and the
  focused pricing/risk/generator tests passed.
- Node 22: the M24 parser suite passed (18 tests); V2 server tests passed (18
  tests); worker/web Vitest passed (113 files, 2,252 tests, 1 platform-specific
  file skipped); V2 script tests passed (59 tests); and the import inventory
  passed with 82 upstream paths and 594 candidate files.
- Node 22 V2 production build and offline smoke passed. M24's offline browser
  acceptance passed for desktop/mobile layout, missing/unbounded states,
  provenance, units, error/clear states, and zero network/API calls.
- The local secure-storage tests used a private temporary directory on ext4
  because this host's default `/tmp` is tmpfs and is outside those tests'
  supported filesystem set.
- `git diff --check` passed.
