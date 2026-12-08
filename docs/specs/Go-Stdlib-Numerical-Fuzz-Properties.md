---
type: Specification
title: Bounded Go standard-library fuzz properties for pricing and risk reports
timestamp: 2026-12-07T00:00:00Z
status: implemented
---

# Bounded Go fuzz properties for pricing and descriptive risk

## Behavior

The standard-library `testing.F` targets exercise bounded caller-supplied
inputs for Black-Scholes call and put values, vertical and iron-condor
expiration payoffs, and descriptive portfolio-risk reports. Pricing checks
finite successful results, nonnegative price/gamma/vega, put-call price and
delta parity, equal call/put gamma and vega, and rho sign bounds. A model-domain
error is accepted only with a zero result. A discovered tail-arithmetic case is
kept as an explicit seed for that fail-closed contract.

Payoff targets compare the reported finite profit/loss bounds with values at
zero, every strike, both tails, and another generated terminal spot. The risk
target creates one to four synthetic supplied positions with optional missing
fields; it checks coverage, gross versus net exposure, absolute-net
consistency, and that configured limit labels match available values and
thresholds. Missing inputs stay unavailable.

Go CI executes each target for three seconds with two workers. Ordinary Go
tests execute every committed fuzz seed.

## Safety and scope

All inputs are generated locally and mapped into bounded domains. The targets
exercise pricing, payoff, and the read-only `AnalyzePortfolioRisk` report only.
They do not load market or account state and do not call network, strategy,
broker, risk-guard, or order paths. No dependency or `go.mod` change is
introduced. The repository CI toolchain remains Go 1.26.11; the local toolchain
used for recorded checks was Go 1.26.8 linux/amd64. The module minimum and
desktop toolchain were not changed.

## Changed files

- `.github/workflows/ci.yml`: add bounded active runs for all four fuzz targets.
- `pkg/pricing/pricing_fuzz_test.go`: numerical call/put Greek properties and
  fail-closed seed.
- `pkg/pricing/structures_fuzz_test.go`: vertical-spread and iron-condor
  expiration payoff properties.
- `pkg/risk/portfolio_report_fuzz_test.go`: descriptive report coverage and
  limit-label properties for supplied synthetic positions.
- `docs/specs/Go-Stdlib-Numerical-Fuzz-Properties.md`: this specification and
  local verification record.

## Verification

On Linux with Go 1.26.8, the following passed before independent review:

- `go test ./...` and `go test -race ./...`.
- `go build ./...` and `go vet ./...`.
- Active fuzz runs for five seconds each with `-parallel=2`:
  `FuzzCalculateGreeksInvariants` (355,156 executions),
  `FuzzVerticalSpreadPayoffBounds` (187,014),
  `FuzzIronCondorPayoffBounds` (225,183), and
  `FuzzPortfolioRiskDescriptiveLimits` (82,685).
- Focused pricing/risk tests, CI YAML parsing, and `git diff --check`.

The required hosted review and exact-head CI results are recorded in the PR.
