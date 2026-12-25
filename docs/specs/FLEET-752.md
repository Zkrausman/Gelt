---
ticket: FLEET-752
title: Forward barbell drawdown episodes
base: 8e7e6b8770c484faa3050323984da3ee3289b966
tier: 1
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
evidence: synthetic
---

## Scope

`internal/barbell500/episodes.go` computes exact drawdowns from strictly
increasing UTC day starts and positive post-cost equity marks. A decline
starts at the latest high. Equal lows keep the first trough. Returning to
or above the peak closes the episode permanently. Count elapsed sessions
from the peak through recovery or the final mark. An open episode has
`recovered: false` and an empty recovery date.

`cmd/gelt-shadow-fleet/barbell500_forward.go` adds `drawdown_episodes` to
both `simulate-barbell-forward -json` modes, including an empty array for
flat books. The existing simulator supplies only its final mark. A separate
pass uses its book and signal functions and checks the summary before
publication. Equity displays cents. Fractional depth uses eight decimal
places, equivalent to the six places of the existing percentage summary.
Legacy anchored receipts remain readable. Replacement retains the history
guards and rejects changes to previously recovered episodes.

## Synthetic evidence

- `internal/barbell500/episodes_test.go` checks that 500, 450, 475, 500,
  490, 460 yields a recovered 0.1 decline and an open 0.08 decline. It
  also covers exact thirds, repeated highs and lows and invalid inputs.
- `cmd/gelt-shadow-fleet/barbell500_episodes_test.go` compares fixed and
  inverse-volatility CLI output with published bytes and independent
  prefix replays. It checks holiday marks, malformed priors, rollback and
  a revised tape that would rewrite an earlier recovery.
- Integration remains blocked by the pinned forward vector and Cobalt's
  strict private receipt reader. Both must recognize the added field
  before release. No strategy, execution or breaker changes are authorized.
