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
- `pkg/server/cobalt_v2_barbell_forward.go` decodes the optional array
  for canonical comparison only. Both digest and Cobalt read legacy,
  mixed and enriched fixed and inverse-volatility files. Replacing each
  legacy file preserves the exact public barbell projection.
- `testdata/wire_contracts.json` adds only the compiled synthetic episode
  to the existing forward vector. The May 28 peak of $500 recovers on
  May 30 after a $499.44 trough. The displayed fractional loss is
  0.00112219. Only the corpus digest in `test/shadow_e2e/wire_replay_test.go`
  changes, from `bc5a19de21ae04f2529de3335a0444c15d7078fd9fe8ce11c7ade2a555de290f`
  to `ca7ab3b13a9a524d3f27e43250fb85d2bb6b5cc9deb58739e430021aa209b611`.
