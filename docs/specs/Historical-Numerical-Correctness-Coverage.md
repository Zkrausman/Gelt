---
type: Specification
title: Historical numerical correctness coverage audit
status: implemented
timestamp: 2026-12-07T00:00:00Z
---

# Audit scope

Audited all 34 merged pull requests #130 through #163 against their change
summaries and the current numerical code/tests. The coverage target is the
zero-dependency pricing, descriptive risk, and option backtest surface in
`pkg/pricing`, `pkg/risk`, and `pkg/backtest`. This audit adds no provider,
account, strategy, or execution behavior.

# Covered and deferred mapping

| Historical PRs | Correctness class | Regression coverage and disposition |
| --- | --- | --- |
| #139, #145, #146 | Black-Scholes values, IV, put-call parity, and Greek sensitivity bounds | `FuzzCalculateGreeksInvariants` checks call/put price and delta parity, delta and rho ranges, gamma/vega signs and equality, and finite outputs. `TestPutCallParityGreeksAndFiniteDifferences`, reference values, and invalid-input tests provide deterministic checks. Covered. |
| #147, #149 | Supplied-position marks and descriptive drawdown basis | `TestAnalyzeOptionPositionsComputesPeakToTroughDrawdown` checks peak, trough, value, and timestamps; `TestAnalyzeOptionPositionsAllowsModelDrawdownBeyondOneHundredPercent` checks a large reported loss. The UI has no independent drawdown formula. Covered by existing backtest counterexamples. |
| #148 | Caller-supplied portfolio aggregates, missingness, limit labels, and drawdown | `FuzzPortfolioRiskDescriptiveLimits` now varies current equity and checks the resulting supplied-equity drawdown across generated bounded cases, while retaining coverage and informational-limit assertions. Deterministic tests cover missing equity and NaN/Inf rejection. Strengthened without adding another fuzz target. |
| #150 | Defined-risk vertical spread and iron-condor payoff extrema | Existing payoff fuzz targets now exercise both vertical directions and both condor orientations. Their bound oracle computes each leg's intrinsic payoff directly from input terms, independently of `PayoffAtExpiration`, and compares strike/tail extrema with reported caps. `TestExpirationPayoffProfiles` retains deterministic debit, credit, condor, and unbounded-structure examples. Strengthened in place. |
| #151, #152 | Scenario valuation, exact-expiry behavior, unavailable states, and read-only display | Existing `pkg/risk/scenario_stress_test.go` checks model value changes, missing-domain states, expiration, and the 500% IV boundary. The M24 page parses and displays producer output without recalculating it. Covered; no duplicate UI arithmetic test added. |
| #154 | Inclusive 500% IV domain and bounded stress shocks | `TestExtendedVolatilityDomainAndModelDomainError`, structure-domain tests, and `TestOptionStressAcceptsExtendedIVDomainAndKeepsShockAxisBounds` check accepted and rejected edges. Covered deterministically; the Greek fuzz target remains restricted to stable interior calculations. |
| #156 | Deep-tail subnormal Black-Scholes price roundoff | `TestCalculateClampsNegativeCallOnlyWithinCDFRoundoffEnvelope` proves the accepted raw price is negative but within the CDF-weighted tolerance before asserting the zero clamp; `TestCalculateNumericalTailErrorFailsClosed` proves a separate negative is beyond the allowance and remains `ErrModelDomain`. The supported-domain test retains nearby spot cases. Covered by deterministic boundary cases. |
| #157 | NaN/Inf in high-water mark, equity, threshold, and reset | `TestEquityCurveMonitorFailsClosedOnInvalidArithmeticInputs`, `TestEquityCurveMonitorInvalidResetCannotClearHalt`, and `TestNewEquityCurveMonitorWithNonfiniteInitialEquityStartsHalted` cover the inputs directly. Descriptive portfolio/backtest NaN/Inf rejection has separate table tests. Covered; no nonfinite fuzz duplicate added. |
| #158 | Lost small residual after large signed cancellation | `TestAnalyzePortfolioRiskNetExposureRetainsResidualAfterCancellation` independently expects the $1 net exposure and exceeded zero limit; `TestAnalyzeOptionStressNetValueRetainsResidualAfterCancellation` expects the small modeled residual. Covered by exact deterministic counterexamples. |
| #160, #162 | Offline replay numerical oracles and active generated-input invariants | The replay suite retains deterministic pricing, Greeks, IV, parity, payoff, risk, and missing-data checks. The four existing `testing.F` targets are retained and strengthened only where coverage was missing; no duplicate target was added. Covered. |

# Deferred or non-applicable changes in the audited range

- #130 and #131 read and validate broker response values; they do not implement
  pricing, portfolio aggregation, or backtest formulas.
- #132, #142, and #161 change documentation or static-analysis tooling only.
- #133, #134, #135, #136, and #137 focus on fixture validation, persistence, or
  read-only formatting. Their numeric inputs are not transformed by the three
  target packages.
- #138 calculates retrospective shadow metrics in `pkg/shadow`; that package is
  outside this task's requested numerical targets and is not represented as
  covered here. #143 similarly replays supplied receipt facts without pricing
  or risk aggregation.
- #140, #141, #144, #155, and #159 add read-only views, lookup, evidence, or
  pagination/schema handling without numerical analytics.
- #153 is a delivery record; #163 is local UI tooling. Neither changes numeric
  behavior.

# Changed files

- `pkg/pricing/structures_fuzz_test.go`
- `pkg/risk/portfolio_report_fuzz_test.go`
- `docs/specs/Historical-Numerical-Correctness-Coverage.md`

# Verification evidence

Go 1.26.8 on Linux passed the focused
`go test ./pkg/pricing ./pkg/risk ./pkg/backtest -count=1` run and the complete `go test ./...`,
`go test -race ./...`, `go build ./...`, and `go vet ./...` gates. All four
existing active fuzz targets passed for three seconds each with two workers:
`FuzzCalculateGreeksInvariants` (212,202 executions),
`FuzzVerticalSpreadPayoffBounds` (67,753), `FuzzIronCondorPayoffBounds`
(99,307), and `FuzzPortfolioRiskDescriptiveLimits` (46,778; one new corpus
input without a failure). `git diff --check` passed.

Exact-head hosted CI and independent final review must pass before merge; their
results are recorded on the pull request.

Independent reviews of the payoff/drawdown test changes found no blocker or
high-severity issue. A separate mapping review compared all #130–#163 merged
PR summaries with this table and found no in-scope omissions or misclassified
deferred changes.
