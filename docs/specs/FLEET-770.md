---
ticket: FLEET-770
title: Signed-variance forward shadow and lifecycle demotion
base: 253309a3c2ce09232e04eb65a77dcec2d7a36115
scope: Offline synthetic verification of forward and lifecycle operations
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_accessed: false
---

## Behavior

Both `simulate-barbell-forward` and `eval-barbell-lifecycle` accept
`-strategy 120d-signedvar` and `-strategy lowvol-signedvar`. Omission
still selects `lowvol`. The existing `lowvol` and `120d` strategies retain
their VolCap rules, filenames and fees, including 15/25 bp for fixed crypto.

The BTC gate uses 28 completed returns from 29 closes through the prior
close. It replaces VolCap and governs both coins at each open. A veto
exits a continuing holding in both the traded and equal-budget sizing
accounts. The ETF follows the five-session 120d plan or daily lowvol.
Forward warmup, calendar phase and carried marks follow the existing
forward strategies. The last open never forces settlement.

Both signed strategies use 1x costs with 25/25 bp crypto, two initial
$225 budgets and a separate $50 reserve. InvVol sizes from prior control
marks only. An exit below $10 freezes resizing and carries the position
until saleable. Equity at or below $425 or a drawdown of at least 15%
latches the breaker. Each sleeve can unwind at its next saleable open.

## Private receipts

| Selector | Allocation | File | Strategy |
| --- | --- | --- | --- |
| 120d-signedvar | fixed | barbell.120d.signedvar.forward.json | barbell500-120d-signedvar-fixed |
| 120d-signedvar | invvol | barbell.120d.signedvar.invvol.forward.json | barbell500-120d-signedvar-invvol |
| lowvol-signedvar | fixed | barbell.lowvol.signedvar.forward.json | barbell500-lowvol-signedvar-fixed |
| lowvol-signedvar | invvol | barbell.lowvol.signedvar.invvol.forward.json | barbell500-lowvol-signedvar-invvol |

Publish once with and once without `-invvol` for a matching pair. Each
0600 atomic receipt includes exact `drawdown_episodes`. Lifecycle checks
the two tape hashes, replays the pair, compares the summaries and exact
episodes, and routes the verified marks through `EvaluateBarbell` and
`RouteBarbell`. Demotion grants no execution authority. This change
covers forward and lifecycle only. Digest, collection and services stay
unchanged.

## Changed files and synthetic evidence

- `internal/barbell500/forward_signedvar.go` and
  `internal/barbell500/forward_signedvar_test.go` implement the two APIs
  and compare all four flat prefixes with the 1x `signedReplay` run under
  `EnforceBreaker`. The fixture buys ETH at open 56 with gross exposure
  $225 / 1.0025, keeps that endpoint open, then exits at open 57 on a
  BTC veto alone. Tests check the control fills, prior-close timing,
  ETF cadence, cap freeze, release after a blocked exit and exact episodes.
- `cmd/gelt-shadow-fleet/barbell500_forward.go` and
  `cmd/gelt-shadow-fleet/barbell500_forward_signedvar_test.go` bind the
  strategy, allocation and private filename and check repeatable publication.
- `cmd/gelt-shadow-fleet/barbell500_lifecycle.go` and
  `cmd/gelt-shadow-fleet/barbell500_lifecycle_signedvar_test.go` select
  the pair and test observation, drawdown decay, hard demotion and
  rejection of mismatched holdings or a forged recovery date.
- `docs/specs/FLEET-770.md` records the contract and checks.

Run under the shared heavy-test lock from the checkout root with Go 1.26.12.

```sh
export GOFLAGS=-buildvcs=false GOTMPDIR="$HOME/.cache/gotmp"
go test -p 2 -count=1 -run 'Test(ForwardSignedVar|BarbellForward|BarbellLifecycle)' ./internal/barbell500 ./cmd/gelt-shadow-fleet
```

Evidence uses invented tapes only. No holdout, broker, order, spend,
qualification, activation or deployment is involved.
