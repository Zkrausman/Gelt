---
type: Specification
title: M22 offline multi-leg option payoff analytics
timestamp: 2026-12-07T00:00:00Z
status: implementation-candidate
execution_enabled: false
---

# M22: offline multi-leg option payoff analytics

## Goal and scope

Add bounded deterministic APIs in `pkg/pricing` and `pkg/backtest` for static
expiration payoff analysis and historical valuation of explicitly supplied
multi-leg option positions. Supported shapes are calls or puts in a vertical
spread, an iron condor, a straddle, or a strangle. The APIs report signed net
theoretical value and Greeks when available, historical midpoint values and
P&L attribution, maximum profit/loss including unbounded tails, and all
isolated or flat-interval break-even regions.

This is Tier 1 offline numerical analysis. Inputs are fictional or recorded
facts expressly supplied to the call. No provider lookup, market access,
strategy selection, recommendation, account action, order, fill, exercise,
assignment, or execution integration is introduced. Existing `Engine.Run`
behavior is unchanged. Floating-point amounts are analytics, not exact
accounting.

## Pricing API

`pricing.AnalyzeExpirationPayoff(OptionStructure)` and
`pricing.PayoffAtExpiration(OptionStructure, terminalSpot)` compute static
position P&L from explicit per-share premiums, signed quantities and explicit
contract multipliers. Nonnegative terminal underlying values are considered.
The payoff is quantity × multiplier × (intrinsic value − supplied premium).
No volatility, time value, fees, financing, taxes or early exercise is modeled.

`pricing.AnalyzeStructure(OptionStructure, StructureMarket)` additionally sums
bounded European Black-Scholes values and position-scaled net delta, gamma,
vega, theta and rho. Spot, time, rate and continuous dividend yield are shared
by the legs; annualized volatility is supplied per leg. The underlying pricing
package's model domain and error behavior apply. Greeks are nil at exact
expiration; net model value remains intrinsic. Vega/rho are per absolute 1.0
change and theta is per model year. No volatility fitting or calibration is
performed by this API.

Each structure contains two or four legs. Quantities are nonzero signed
integers in `[-10,000, 10,000]`; multipliers are integers in `[1, 10,000]`;
strike is in `[0.01, 1,000,000]`; per-share premium is in `[0, 1,000,000]`.
For model valuation, each annualized volatility must be within the existing
pricing domain `[0.01, 5]`. Nonfinite values or out-of-domain market values
fail closed.

Shape rules are deliberately narrow and order-independent:

- A vertical spread has two different strikes of the same option type, equal
  absolute quantity and multiplier, and opposite sides.
- A straddle has one call and one put at the same strike, equal size and
  multiplier, and the same side.
- A strangle has one call and one put with the put strike below the call
  strike, equal size and multiplier, and the same side.
- An iron condor has two ordered put strikes below two ordered call strikes,
  equal size and multiplier for all legs, separated short strikes, and either
  the standard short-condor or long-condor wing orientation.

`PayoffLimit.Value` is a signed P&L extremum: greatest P&L for maximum profit,
least P&L for maximum loss. It can be negative for a guaranteed loss or
positive for a guaranteed gain. When `Unbounded` is true, `Value` is ignored;
the respective limit is positive or negative infinity. Break-even output
represents isolated points as equal finite endpoints, flat intervals with two
finite endpoints, and upper-unbounded intervals as `[LowerSpot, +infinity)`.
At payoff knots, zero comparison uses a 32-machine-epsilon tolerance relative
to the sum of absolute leg contributions. Output roots and limits are finite
`float64` approximations.

## Historical structure API

`backtest.AnalyzeOptionStructures(OptionStructureAnalyticsInput)` accepts the
existing explicit open-position and chronological chain inputs plus named
structure definitions referencing position IDs. Every position must belong
to exactly one structure; duplicate, missing, or unknown IDs reject. A
structure's legs must have the same normalized expiration and underlying.
Supported structure leg counts and shape rules match `pkg/pricing`; each
position's entry premium defines its static payoff profile.

The input shares `AnalyzeOptionPositions` validation and bounds: 1 to 1,000
positions, 1 to 10,000 ordered snapshots, 500 structures maximum, 10,000
quotes per snapshot, 1,000,000 quotes total, and at most 100,000
position/snapshot marks. Inputs are normalized to UTC without mutating caller
slices. Snapshots must contain matching quotes for active positions; missing
active quotes fail the entire request. All supplied positions must be active by
the last snapshot.

Each structure result contains its `pricing.ExpirationPayoff`, sorted position
IDs, and one mark for every portfolio snapshot. A leg is available at or after
its supplied entry instant. If not all structure legs are active, the mark is
`structure_incomplete`; aggregate pointers stay nil. With every leg active,
market value and midpoint unrealized P&L are summed with signed quantity and
multiplier. Model value and net Greeks are independently unavailable when a
leg lacks the corresponding model output. Pricing statuses distinguish
`modeled`, `intrinsic_at_expiration`, `pricing_unavailable` and
`structure_incomplete`. A nil aggregate means unavailable, not zero. Missing
midpoint/model values do not get fabricated. Per-leg observations and structure
aggregates are separately owned result values.

Historical model prices and Greeks use the existing M19 process: arithmetic
quote midpoint, implied-volatility inversion where bounded, European
Black-Scholes, continuous rate/yield assumptions and ACT/365 to expiration.
At expiry intrinsic values remain available while IV and Greeks are nil. The
existing M19 portfolio output is returned alongside the structure-level view;
its drawdown and position outcome summary retain M19 semantics.

## Assumptions and exclusions

- Supplied option positions are open lots, not orders, fills or advice.
- Positions within a structure share one expiration; the market chain may
  include more than one expiration across different structures.
- Option payoff is European intrinsic value at the terminal spot. Physical
  deliverable details and contract-adjustment changes are represented only by
  the caller-supplied multiplier, if at all.
- P&L begins from the caller-supplied entry premium. It excludes commissions,
  bid/ask execution effects beyond midpoint marking, fees, financing, taxes,
  collateral/margin, cash flows, exercise/assignment and liquidation.
- No market data, option chain, external implied volatility or historical
  position is fetched. In historical analytics, bounded implied volatility is
  derived deterministically from the explicitly supplied quote midpoint when
  the existing pricing solver can bracket it.

## Changed files

- `pkg/pricing/structures.go`: supported multi-leg shapes, bounded validation,
  pricing/Greeks aggregation, terminal payoff profile, extrema, unbounded tails
  and break-even regions.
- `pkg/pricing/structures_test.go`: calls/puts, verticals, iron condors,
  straddles/strangles, payoff roots and intervals, signed extrema, model/Greek
  numerical references, domain failures, no-mutation and concurrent calls.
- `pkg/backtest/option_structures.go`: position grouping, shape and identity
  validation, static profiles, historical structure marks and honest missing
  model/leg states.
- `pkg/backtest/option_structures_test.go`: complete/incomplete/expiry and
  pricing-unavailable marks, aggregate comparisons, invalid groupings, missing
  quotes, deterministic concurrency and input ownership checks.
- `pkg/backtest/README.md`: public package documentation and M22 assumptions.
- `docs/specs/M22-Offline-Multi-Leg-Option-Payoff-Analytics.md`: this
  implementation specification and verification report.

## Verification and review

Local verification on Go 1.26.1 passed:

- `GOTOOLCHAIN=go1.26.1 go test ./pkg/pricing ./pkg/backtest -count=1`
- `GOTOOLCHAIN=go1.26.1 go build ./...`
- `GOTOOLCHAIN=go1.26.1 go test -race ./...`
- `GOTOOLCHAIN=go1.26.1 go vet ./...`
- `git diff --cached --check`

The full race run passed every package, including `pkg/backtest` and
`pkg/pricing`. Self-review checked the complete six-file diff against the
offline scope, bounded numeric inputs, model-domain behavior, unavailable
states, ownership, and no-execution guardrails.

Independent initial functional review: clean. Independent initial adversarial
review found a medium documentation mismatch about implied-volatility
inference. The spec now says historical analytics derive bounded IV from the
explicitly supplied midpoint when the solver can bracket it, and no external
IV or market data is fetched. Both independent remediation-delta reviews were
clean. Final full-diff reviews and exact-head hosted CI are required before
merge; their evidence will be available on the associated pull request.

These checks do not establish financial model adequacy or external input
authenticity.

## Deterministic bounded-payoff property follow-up

`pkg/pricing/bounded_properties_test.go` adds deterministic coverage for 160
vertical spreads and 80 iron condors across strikes, premiums, quantities,
multipliers, option types and orientations. It compares reported finite profit
and loss limits to independently summed payoffs at the strike knots and flat
tails, and checks production payoffs against the direct per-leg calculation
using contribution-scaled tolerances. No payoff implementation defect was
reproduced in this slice, so production analytics code is unchanged.

Focused verification passed:
`go test -p 1 ./pkg/pricing -run 'TestBoundedPutCallParityAndFiniteGreeks|TestBoundedVerticalAndCondorPayoffsMatchKnotExtrema' -count=1`.
`git diff --check` passed. Hosted CI passed on code head
`d438361ee18da1c4afbd2b9530a19854c641336c` (run 48362664317): lint,
vulnerability check, build, tests, bounded numerical fuzz targets, and vet.
Fresh functional and adversarial reviews of that code head reported no
blocker/high findings. This closeout update requires final exact-head review and
verification before merge.

## Delivery record

Implementation candidate; pull request, final review, exact-head CI, merge SHA
and clean-master verification remain delivery gates.
