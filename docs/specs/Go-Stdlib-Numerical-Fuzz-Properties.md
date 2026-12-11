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
delta parity, equal call/put gamma and vega, and valid delta/rho signs and
bounds. Generated Greek inputs stay near the money in a stable supported range,
and every generated call and put must calculate successfully so each case
checks parity. A separate fixed deep-tail case verifies the model's
`ErrModelDomain` zero-result fail-closed contract.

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
introduced by this fuzz-properties change. When it was verified, repository CI
used Go 1.26.11 and the local toolchain was Go 1.26.8 linux/amd64. The current
module minimum and CI patch are recorded in the
[2026 standard-library and x/net remediation](Go-2026-Standard-Library-and-xnet-Security-Remediation.md).

## Changed files

- `.github/workflows/ci.yml`: add bounded active runs for all four fuzz targets.
- `pkg/pricing/pricing_fuzz_test.go`: numerical call/put Greek properties and a
  deterministic deep-tail fail-closed test.
- `pkg/pricing/structures_fuzz_test.go`: vertical-spread and iron-condor
  expiration payoff properties.
- `pkg/risk/portfolio_report_fuzz_test.go`: descriptive report coverage and
  limit-label properties for supplied synthetic positions.
- `docs/specs/Go-Stdlib-Numerical-Fuzz-Properties.md`: this specification and
  local verification record.

## Verification

On Linux with Go 1.26.8, the following passed before final independent review:

- Focused `go test ./pkg/pricing ./pkg/risk`, `go test ./...`, and
  `go test -race ./...`.
- `go build ./...` and `go vet ./...`.
- Active fuzz runs for five seconds each with `-parallel=2`:
  - `FuzzCalculateGreeksInvariants`, `FuzzVerticalSpreadPayoffBounds`,
    `FuzzIronCondorPayoffBounds`, and `FuzzPortfolioRiskDescriptiveLimits`.
- The separate tail regression passed with both local Go 1.26.8 and CI Go
  1.26.11.
- Pinned golangci-lint v2.15.0 reported zero new issues against the PR base.
  Pinned govulncheck v1.10.0 default text mode found no vulnerable call paths;
  it also reported one imported-package and 43 required-module advisories with
  no vulnerable call paths.
- CI YAML parsing and `git diff --check`.

Initial functional and adversarial reviews found no blocker/high issues. The
adversarial reviewer suggested narrowing the Greek fuzz domain; the revised
fuzz target and deterministic tail test passed fresh functional and adversarial
delta reviews with no blocker/high findings.

The required hosted review and exact-head CI results are recorded in the PR.
