---
ticket: FLEET-774
title: Signed variance with entry-only VolCap in forward shadow and pinned qualification
base: ba3fd4dcc5e0d5d8f68533b45c57e7c23f1c3cde
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_accessed: false
qualification_manifest_sha256: fde688217b9f845eb59d6daa74b16b901c9f19e7aed6c5654c64b443e460144b
---

## Scope

The forward and lifecycle operators accept `120d-conjunction` and
`lowvol-conjunction`. The default remains `lowvol`. Existing forward
selectors, receipt names and fee schedules stay unchanged.

| Selector | Allocation | Private receipt |
| --- | --- | --- |
| 120d-conjunction | fixed | barbell.120d.conjunction.forward.json |
| 120d-conjunction | invvol | barbell.120d.conjunction.invvol.forward.json |
| lowvol-conjunction | fixed | barbell.lowvol.conjunction.forward.json |
| lowvol-conjunction | invvol | barbell.lowvol.conjunction.invvol.forward.json |

The crypto winner must pass the 55-session breakout and the entry-only
20-return population standard deviation limit of strictly less than 4%.
There is no fallback to another coin. The BTC gate evaluates the 28
completed daily returns ending before each open. It vetoes entry and
forces exit on both the traded and equal-budget control books. VolCap
alone cannot force an exit. Both allocation modes use 25 bp on each
crypto side and 5 bp on each ETF side at 1x.

Each account starts with $225 per sleeve and $50 reserve. A blocked
sub-$10 exit freezes resizing. Equity at or below $425 or a decline of
at least 15% from peak latches the breaker. Forward marks remain open.
Lifecycle independently replays both selected receipts, including
lossless drawdown episodes, before evaluating shadow-only demotion.

## Frozen qualification

The only new candidate is `barbell500-120d-signedvar-volcap-invvol`.
The SHA-256 above selects the fixed 120d plan, both filters and bounded
inverse-volatility allocation. The legacy `barbell500-225-225` pin remains
`f8dc7ebcc28402ba84a7468745372b15ec39246bcbeff9ec971165ea3b401069`.
The qualification operator binds the exact private bytes once and accepts
no strategy, fee or risk overrides. Both windows start with fresh accounts
and retain earlier closes and the 2021 rotation phase. Each sleeve must
finish flat at its own final open. The strict gates still use all three
cost tiers and positive 2x net return.

## Files and synthetic checks

- `internal/barbell500/forward_conjunction.go` and
  `forward_conjunction_test.go` cover the shared account, a quiet ETH
  entry, a volatile continuing hold, a BTC-only exit, a blocked sale and
  exact 1x parity with the four manifest replays on flat prefixes.
- `internal/barbell500/qualification.go` and `qualification_test.go`
  cover independent windows, matched fees, breaker flattening and
  refusal of unsettled terminal positions.
- In `cmd/gelt-shadow-fleet/`, `barbell500_forward.go`,
  `barbell500_forward_conjunction_test.go`, `barbell500_lifecycle.go`
  and `barbell500_lifecycle_conjunction_test.go` cover selector isolation,
  atomic 0600 receipts, recovery, decay, hard demotion and tamper refusal.
- `cmd/gelt-shadow-fleet/barbell500_holdout.go` and
  `barbell500_holdout_test.go` bind and test the new
  `manifests/candidates/qualification/barbell500-120d-signedvar-volcap-invvol.json`
  alongside the unchanged legacy pin.
- In `cmd/gelt-shadow-fleet/`, `operator.go` dispatches `qualify-barbell`
  through the existing `qualify-barbell500-holdout` argument checks.
  `daily_digest.go` validates the fifth qualification pin.
  `daily_digest_test.go`, `daily_digest_closed_loop_test.go`,
  `test/shadow_e2e/daily_digest_e2e_test.go` and
  `test/shadow_e2e/closed_loop_digest_e2e_test.go` change only the
  expected pin count from four to five.
- `docs/specs/FLEET-774.md` records the contract.

Qualification fixtures use invented prices and calendars only. Synthetic
gate results grant no qualification, holdout access, activation, orders,
spend or deployment authority.

## Local verification and integration boundary

Go 1.26.12 focused tests passed for the four manifest replay comparisons,
entry-only VolCap, both gate exits, blocked-sale accounting, qualification
windows, actual inverse-volatility sizing, pin refusal, forward publication
and lifecycle demotion. Scoped lint found zero new issues. Architecture
remained 48/49 with no new islands or inversions and zero M2 findings.

The fifth JSON file previously made the four-pin inventory reject the
whole digest. The digest now validates the conjunction SHA-256 alongside
all four prior pins and continues to mark every entry `NOT_QUALIFIED`.
The two qualification operation names must produce identical receipt
digests for the same synthetic input bytes.
