---
ticket: FLEET-780
title: LowVol capped core forward shadow and lifecycle demotion
base: 504962ca3575f69b3b7f0bc0303055340e59661e
scope: Tier 1 offline synthetic verification
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_accessed: false
---

## Contract

Both `simulate-barbell-forward` and `eval-barbell-lifecycle` accept
`-strategy lowvol-capped-core`. The default stays `lowvol`. The fixed
receipt is `barbell.cappedcore.forward.json`. Adding `-invvol` to the
simulation selects `barbell.cappedcore.invvol.forward.json`. Lifecycle
requires both private receipts from the same as-of and exact input bytes.
The forward writer keeps the existing locked 0600 atomic publication,
history, recovered-episode and breaker checks.

Each account starts with $225 per sleeve and $50 reserved. Use prior
completed closes and 1× fees. After the initial $500 mark, 121 ETF
closes suffice for LowVol even while crypto warms up. Otherwise retain
the joint readiness rule. Crypto always needs its own breakout history.
Require SPY strictly above its last 200-session mean for QQQ, SMH and
XLE. Missing history vetoes those winners. GLD and TLT are exempt.
The signed BTC gate applies to crypto entries and holds. VolCap applies
only at entry. Both crypto sides cost 25 bp.

InvVol uses the independent equal-budget control. Clamp the ETF budget
at $225 before transfers and leave excess idle. Appreciation may carry
a position above its budget. An exit below $10 freezes resizing while
the position remains marked. Equity at or below $425 or drawdown at
least 15% latches the halt. Retry liquidation on saleable opens.
Keep the final open mark and compute episodes before display rounding.

## Files and verification

- `internal/barbell500/forward_capped_core.go` and
  `internal/barbell500/forward_capped_core_test.go` implement replay and
  compare 105 synthetic daily marks against the frozen defense path,
  plus final equity and maximum drawdown against
  `defenseReplay(cappedCore, allocator)` at 1× with `EnforceBreaker`.
  The #577 constant is `macro6_lowvol_spy200_cap225`. Both allocations
  are flat before the historical terminal sale. Tests also cover SPY
  equality, current-close perturbation, exact fees and episodes,
  blocked exits, recovery and inclusive breaker boundaries.
- `cmd/gelt-shadow-fleet/barbell500_forward.go` and
  `cmd/gelt-shadow-fleet/barbell500_forward_capped_core_test.go`
  bind the selector to distinct identities and test private publication,
  idle budget, deterministic replacement and history truncation.
- `cmd/gelt-shadow-fleet/barbell500_lifecycle.go` and
  `cmd/gelt-shadow-fleet/barbell500_lifecycle_capped_core_test.go`
  verify canonical books, replay both receipts and exercise observation,
  decay, hard demotion and rejection of mismatched identity, episodes,
  caps or tape pins.
- `docs/specs/FLEET-780.md` records scope and evidence.

Run `go test -p 2 -count=1 -run CappedCore ./internal/barbell500 ./cmd/gelt-shadow-fleet`
under the shared heavy-test lock. All prices are invented. No runtime
launch, live OOS observations, market reads, Holdout access, orders,
credentials, spending, unit changes or qualification are part of this work.

## Synthetic acceptance evidence

The compiled `./cmd/gelt-shadow-fleet` entrypoint consumed 210 invented
ETF sessions and 92 invented daily frames in private scratch space.
First and repeated writes were byte-identical at mode 0600. The fixed
book retained $225/$225. InvVol clipped $300/$150 to $225/$150.
Both receipt hashes matched lifecycle output. A second breakout produced
two fixed episodes and one InvVol episode. An altered tape pin was
refused with exit 1 and empty stdout. An independent crash case demoted
both books for `HARD_BREAKER`. The boundary fixture pairs a $9.99 blocked
crypto exit with an ETF switch at the prior $225 budget and compares it
with a sale at exactly $10 gross before the $0.025 fee.

A pre-roll regression compares the first three daily marks of an early
GLD round trip with the frozen InvVol replay. A six-frame CLI fixture
also checks replacement and lifecycle verification while crypto warms up.
