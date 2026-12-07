---
type: Specification
title: M19 deterministic offline option position analytics
timestamp: 2026-12-07T00:00:00Z
status: implementation-candidate
execution_enabled: false
---

# M19: deterministic offline option position analytics

## Goal and scope

Add an independent `pkg/backtest` API that analyzes caller-supplied open option
lots against caller-supplied historical or fictional option-chain snapshots.
Calls and puts use the existing bounded `pkg/pricing` library for model value,
implied volatility and Greeks when the provided values are within its supported
domain. The API returns lot-level P&L attribution, call/put subtotals,
marked-equity drawdown and an ending open-position win-rate summary.

This is a deterministic Tier 1 analytics API. It does not fetch or authenticate
data, choose or recommend strategies, create signals, submit or simulate orders,
track fills, operate accounts, or integrate with providers. It does not modify
the existing OHLCV `Engine.Run` behavior.

## Input contract

`AnalyzeOptionPositions(OptionAnalyticsInput)` receives:

- A positive finite `InitialEquity` at most 1e12. It is a model baseline only,
  not cash, buying power, broker equity or a risk limit.
- One to 1,000 open position lots. A lot supplies a unique position ID, one
  contract ID and underlying, European call/put type, strike, expiration instant,
  explicit positive contract multiplier, signed nonzero quantity, per-share entry
  premium, and entry instant. Positive quantity is long; negative is short.
- One to 10,000 strictly chronological snapshots for one underlying. Each
  snapshot supplies its UTC as-of instant, spot, annual continuously compounded
  rate, continuous annual dividend yield and chain quotes. Inputs are normalized
  to UTC with monotonic clock data removed; caller slices are not modified.
- Each quote contains a matching contract identity and finite bid/ask with
  `0 <= bid <= ask <= 1e6`. Duplicate or conflicting contract IDs reject.

The active lots must have a matching quote at every snapshot from entry through
expiration. A missing quote returns `ErrMissingOptionAnalyticsQuote` with an
empty result. A snapshot after an active position's expiration rejects because
exercise, assignment and post-expiry settlement are outside this model. A
position may begin after the first snapshot; it contributes from the first
snapshot at or after its entry instant. All positions must be active by the last
snapshot.

Bounds cap each snapshot at 10,000 quotes, the full request at 1,000,000
quotes, the position/snapshot product at 100,000 marks, unique contract IDs at
10,000, per-lot absolute quantity at 10,000, and contract multiplier at 10,000.
Invalid shape, times, duplicate IDs, unsupported option type, invalid finite or
numeric inputs, and nonfinite results return `ErrInvalidOptionAnalyticsInput`.

## Valuation and analytics assumptions

- The observed mark is the arithmetic midpoint `(bid + ask) / 2`. Reported
  position value is signed quantity times multiplier times midpoint.
- Position unrealized P&L is signed quantity times multiplier times
  `(midpoint - entry premium)`. This is float64 numerical analysis, not exact
  accounting. Entry premium and quote values are per underlying unit.
- For a positive time to expiration within the `pkg/pricing` domain, implied
  volatility is solved from the midpoint. The bounded European Black-Scholes
  model uses the snapshot spot, supplied rate/yield, and ACT/365 time to the
  exact expiration instant. The result reports model value and IV per option
  share; Greeks are scaled by signed quantity and contract multiplier.
- At exact expiration, `pkg/pricing.Calculate` provides intrinsic model value;
  IV and Greeks are unavailable. Positive times outside [1e-6, 10] years,
  nonpositive midpoints and IV targets the pricing package cannot bracket keep
  quote midpoint P&L but leave unsupported model fields nil with an explicit
  pricing status. A nil value means unavailable, not zero.
- Portfolio call/put subtotals are sums of lot unrealized P&L. Model equity is
  initial model equity plus total open-position P&L. It omits cash, financing,
  fees, margin, exercise, assignment and liquidation. Drawdown uses initial
  equity as the starting peak and each subsequent marked equity; percentages
  can exceed 100% if this unfunded model equity becomes negative. A nil peak
  timestamp means the maximum drawdown's peak was the initial baseline.
- Ending position win rate is the percentage of supplied lots with positive
  midpoint unrealized P&L on the last snapshot. Flat lots are not wins. This is
  explicitly not a closed-trade or strategy win rate.

## Changed files

- `pkg/backtest/options_analytics.go`: bounded input validation, contract/quote
  matching, midpoint and `pkg/pricing` valuations, Greeks, P&L attribution,
  equity/drawdown, ending open-position win-rate summary.
- `pkg/backtest/options_analytics_test.go`: independent numerical call/put
  references, model-domain and expiry behavior, P&L attribution, drawdown,
  win-rate, malformed and unavailable inputs, no-mutation and concurrent
  deterministic calls.
- `pkg/backtest/README.md`: public API behavior and limitations.
- This specification: M19 contract, assumptions, changed files and verification.

No dependency, provider, account, strategy, recommendation, execution or order
path is changed.

## Verification and review record

### Candidate verification

On Linux, using Go 1.26.1, the following commands passed:

- `go test ./pkg/backtest -run '^TestAnalyzeOptionPositions' -count=1`
- `go test -race ./pkg/backtest -run '^TestAnalyzeOptionPositions' -count=1`
- `go build ./...`
- `go test -race ./...`
- `go vet ./...`
- `git diff --check`

The full race suite included all repository Go packages. Final exact-head
verification and hosted CI remain merge gates.

### Initial independent review

The complete candidate patch at `2494bf98f41fb28b5c0e8d2f76369cb09da2ae7b`,
based on `master` `3039c6b4c1042612d45d2900ea4201a9570a2132`, received fresh
functional and adversarial review from separate reviewers. Both reported no
findings and explicitly confirmed no blocker or high-severity issue remained.
The reviewers inspected the complete supplied diff and the included
`pkg/pricing` API seam. No remediation-delta round was required.

The closeout specification, final complete-diff review, final local
verification, and exact-head hosted CI are still required before merge.
