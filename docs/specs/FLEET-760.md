---
ticket: FLEET-760
title: Evaluate paired barbell forward books offline
base: dab1bb52142a26a110344f3d90e3d786781213c3
tier: 1
tier3_locked: true
route: ROUTE_SHADOW_ONLY
qualification: NOT_QUALIFIED
evidence: synthetic
activation: false
---

## Offline contract

```sh
gelt-shadow-fleet -op eval-barbell-lifecycle -receipts /private/books \
  -etf-tape /private/inputs/etf.json -crypto-tape /private/inputs/daily.json \
  -out /private/audits/result.json
```

`cmd/gelt-shadow-fleet/main.go` dispatches to `barbell500_lifecycle.go`.
Supply the original synthetic tapes and both private files from
`simulate-barbell-forward`, `barbell.forward.json` and
`barbell.invvol.forward.json`. Use clean absolute paths outside repositories,
owned 0700 directories and single-link 0600 input files. Both books must
end at today's UTC midnight. ETF coverage must include the last completed
session at that cutoff. The evaluator checks the two tape hashes, replays
each book and reconciles its summary and complete exact drawdown episodes.
An explicit empty array is valid for a flat book. Missing, stale, future,
unlocked or inconsistent evidence fails the pair without a partial report.

Stdout contains deterministic JSON in fixed then bounded inverse-volatility
order, including receipt hashes and transition dates by UTC bucket start.
Optional `-out` publishes identical bytes to a new private 0600 JSON file
using the existing atomic no-replace exporter.

## Policy and synthetic evidence

- `internal/lifecycle/barbell_bridge.go` uses exact post-cost marks.
  Equity at or below $425 or a loss of at least 15% from the running
  peak latches demotion on that mark for the rest of the book.
  Five consecutive daily marks below peak trigger decay. Returning to
  peak starts cooldown and counts as its first clean day. A second
  consecutive high or tie restores shadow observation. Any new decline
  during cooldown resets it to demoted.
- `internal/router/barbell_demote.go` returns a locked shadow decision
  even on refusal. A demotion records `DEMOTED_TO_SHADOW`. No inventory,
  owner BTC, allocation target, broker, order or activation path is involved.
- `internal/lifecycle/barbell_bridge_test.go` checks exact threshold
  neighbors, escalation, prefix stability, relapse and invalid evidence.
  `internal/router/barbell_demote_test.go` checks the decision table.
  `cmd/gelt-shadow-fleet/barbell500_lifecycle_test.go` exercises synthetic
  paired books, tampering, mixed CLI flags and private export refusal.
