---
ticket: FLEET-601
title: Exact shadow percentage boundaries
scope: Tier 1 synthetic verification
risk: high
activation: false
status: draft
---

# Shadow percentage boundaries

- `pkg/shadow/ensemble.go` keeps the inclusive quote ceiling at the integer
  1,000,000,000. The strategy API supplies floating percentages.
  `EnsembleSignal.setExitPercentages` feeds their shortest round-trip
  numeric tokens into the checked decimal decoder and commits the pair
  together. Zero and negative percentages keep their disabled semantics.
  Invalid exits block a BUY as HOLD before journal entry and leave SELL
  liquidation available.
- `pkg/shadow/evaluator.go` compares exact drawdown and the signed gate as
  fractions. The strict greater-than test, profit factor precedence and
  public percentage metric remain unchanged.
- `pkg/shadow/ensemble_test.go` exercises the ceiling, nonfinite inputs
  and a synthetic `RunSession` cycle through signal and journal readback.
- `pkg/shadow/evaluator_test.go` drives `EvaluatePlan` across an exact tie,
  losses indistinguishable in the display metric, adjacent float limits,
  zero, negative and nonfinite gates.

## Evidence

Against `1ab4050dfcd81ab7474caa2cf6b4e224709175d4`,
`go test -p 2 -count=1 -v ./test/archcheck/...` reduced M2 from **9 to 5**.
The removed findings were the quote comparison at ensemble.go:356,
the two signal fields at ensemble.go:504–505 and the demotion comparison
at evaluator.go:296. No finding was added. M1, W and 17 stayed at zero.
The graph retained 12 existing islands and added none.

The uncached shadow and shadow_e2e packages passed normally and under the race detector with Go 1.26.12,
`-p 2` and `-count=1`. A local `-exec` wrapper set only `TMPDIR` per binary.
The shadow child fixture uses the disk-backed `GOTMPDIR` as its temporary
root. The replay package uses `/tmp` for its five-second deadline.
No selectors, assertions or deadlines changed.
