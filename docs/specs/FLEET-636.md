---
ticket: FLEET-636
base: 347211bdc466cafaaeb016daafc9c70e087ad3cb
scope: offline lifecycle decisions and synthetic replay
tier3_locked: true
activation: false
---

# Causal decay and locked lifecycle transitions

## Evidence contract

An existing per-bar evidence row may include a `decay` object like this
one for a bar ending 2025-01-05. The enclosing row still binds the strategy,
mode, rule digest and bar, and supplies `modeled_slippage_bps`.

```json
{
  "backtest_days": 160,
  "backtest_end": "2024-12-31T00:00:00Z",
  "backtest_mean": "0",
  "backtest_sigma": "0.01",
  "forward": [
    {"bar_ts":"2025-01-01T00:00:00Z","return":"0.037","slippage_bps":"5"},
    {"bar_ts":"2025-01-02T00:00:00Z","return":"0.037","slippage_bps":"5"},
    {"bar_ts":"2025-01-03T00:00:00Z","return":"0.037","slippage_bps":"5"},
    {"bar_ts":"2025-01-04T00:00:00Z","return":"0.037","slippage_bps":"5"},
    {"bar_ts":"2025-01-05T00:00:00Z","return":"0.037","slippage_bps":"5"}
  ]
}
```

The caller supplies a frozen mean and positive sample standard deviation
in daily return units from at least 160 backtest days. These are inputs,
not independently verified estimates. The backtest must end before the
first forward bar. Supply contiguous UTC midnight observations ending on the current bar.
Both `Z` and `+00:00` represent UTC. One to four observations establish a
pinned warm-up prefix with no verdict or clean-bar credit. Safety exits
remain available. Diagnostics begin with the fifth observation. Each return must be at least -1. The detector
replays this prefix in order. A numeric SHA-256 fingerprint in the receipt
binds the moments, modeled cost and committed prefix across restarts.
No historical observations or fitted moments may be revised.

## Decisions

The exact counterpart of `research.monitor._path` uses the standardized
daily residual. The one-sided loss CUSUM deducts 0.35 per day and watches
at 11. At 14 it yields `ALPHA_DECAY`. Both fast CUSUMs deduct 1.5 per day.
Either reaching 11 yields `FAST_BREAK`, including an upside break. The
example above reaches exactly 11 on day five. Each sum floors at zero.

The final five costs determine rolling realized slippage. A drift at or
above the greater of 1 bp and 75% of absolute modeled cost sets a watch.
The existing strict policy limit demotes on either the original observation
or rolling drift. Existing drawdown and observed slippage breaches retain
precedence. Watches alone do not demote. A watch or missing previously
tracked telemetry earns no clean cooldown credit. Without any decay history,
legacy evidence and policy semantics remain unchanged.

A paper or modeled live strategy can demote immediately, including by
explicit request. Only synthetic replay can supply `initial_stage` of
`live_allocated`, and only for immediate exit to `demoted`. A live target,
live hold or false lock fails with `TIER3_LOCKED_OWNER_GATE`. No receipt
can enter live, and the allocator still sizes paper only. After the policy's
positive cooldown of clean bars, observation resumes in `shadow_active`.
This is a simulation with no execution or account access.

## Files

- `internal/lifecycle/decay.go` and `decay_test.go` implement and exercise the detector.
- `internal/lifecycle/input.go` and `decision.go` bind optional telemetry and apply demotions.
- `internal/lifecycle/run.go` and `digest.go` validate replay exits in receipt history and summaries.
- `docs/specs/FLEET-636.md` records this contract and evidence.

## Verification

The following Linux race run passed on Go 1.26.12, including the unchanged
Pillar 2 oracle, boundary and direction checks, same-bar demotion, receipt
replay, telemetry omission, history mutation, cooldown and lock rejection.

```sh
go test -race -p 2 -count=1 -v ./internal/lifecycle/... ./cmd/gelt-lifecycle/... ./test/shadow_e2e/... ./test/archcheck
```

Archcheck reported M1=0, M2=0, W=0, 17=0 and `new=[]` at 35/44 reached
packages. The unrelated L count remained one.

## Same-bar enrollment correction

A first decay observation can arrive after the bar's receipt is committed.
If no safety transition occurs, `internal/lifecycle/run.go` checkpoints its
prefix and day count against the strategy and receipt key in `binding.json`.
On restart the decision uses a copy of the prior metrics. The next appended
receipt carries the pin and clears the pending entry. An already synced
receipt takes precedence after an interrupted checkpoint update.

`TestSuppressedDecayEnrollment` in `internal/lifecycle/decay_test.go`
reproduced acceptance of a changed baseline on the original head. It checks
a same-bar watch, idempotent reloads, rejected baseline and history changes,
missing telemetry without cooldown credit, clean recovery and preservation
of the original receipt bytes.
