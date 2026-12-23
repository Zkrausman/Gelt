---
ticket: FLEET-685
base: 19cda0dbfe6b51a10ca7ad83c6c2c8972ad8dd83
scope: synthetic offline vertical debit spread replay
tier3_locked: true
route: ROUTE_SHADOW_ONLY
options_live_unlock_usd: "2500.00"
activation: false
---

# Multi-day option snapshot replay

## Files and boundary

- `internal/options/replay_snapshots.go` exposes the pure Go function
  `ReplaySnapshots(records, root, spot, cash, fee, closeDTE)`. Its inputs
  are snapshots, the selected root, synthetic entry spot, synthetic cash,
  fee per leg per contract and the UTC calendar close threshold.
- `internal/options/replay_snapshots_test.go` covers exact call accounting,
  exposure limits, forced exits, unchanged marks after close and refusals.
- `test/options_replay/replay_test.go` exercises the public function with
  independent synthetic put records for SPY, QQQ and IBIT.
- `docs/specs/FLEET-685.md` records the assumptions and verification.

The extension imports only time and internal/money. The repository already
classifies internal/options at Layer 2. This change keeps that classification
and adds no upward dependency. No commands, UI, router, services, market
source or data files change. No account state, owner BTC, Paper or live
orders, paid calls or activation. No training or validation data is needed.

## Replay contract

Accept 2–256 strictly increasing UTC observations spanning at least two
UTC dates, up to 128 MiB in aggregate. Multiple captures on one date are
permitted. The caller supplies the observation clock. The SHA-256 basename
binds the bytes only. Each observation passes the unchanged FLEET-672
decodeSnapshot contract, including after liquidation. It requires canonical
indicative JSON, an aligned UTC date, sorted unique allowed compact OCC
symbols, 14–45 DTE, positive uncrossed prices and timestamps on the same
day no later than observation and at most 15 minutes old.

Choose one adjacent same-root, same-right, same-expiry pair at entry
in collector order. Buy the lower call or higher put, with the long
strike strictly nearer spot. Assume one available contract per leg.
Skip an unaffordable candidate before considering later observations.
The first eligible pair fixes both OCC identities. Missing legs while
open or any invalid observation reject the whole replay with no marks.

Apply the existing Replay accounting to each bounded prefix. Pay 100 times
long ask less short bid at entry and mark or close at 100 times long bid
less short ask. Entry debit must be positive and below strike width times
100. Liquidation value must be between zero and width times 100. Require
premium plus all four leg fees within both the $250 test ceiling and
synthetic cash, even on a zero-credit exit. Charge fees only at fills.
Cash plus basis equals initial cash plus realized P&L. Equity adds
unrealized P&L to that same initial cash and realized P&L.

Entry requires DTE strictly above closeDTE, which must be at least two.
Force flattening at the first observed DTE at or below that threshold.
The final supplied observation explicitly closes any open spread.
The collector excludes contracts below 14 DTE, so thresholds below 14
rely on the explicit earlier close. No gap supplies a fill. No settlement,
assignment, rolling or re-entry is inferred. After a forced exit, continue
validating records and carry the flat book without requiring obsolete legs.

Every successful receipt has one mark per input with the snapshot name,
observation time and book. The route and lock fields are fixed outputs.
The $2,500 reference cannot authorize execution at any simulated equity.

## Offline evidence

The focused race run passed for ./internal/options, ./test/options_replay
and ./test/archcheck. The synthetic put case paid $215 and closed for $275
before $2.60 total fees, leaving $307.40 from $250. The call case preserves
a $210.00000000000001 debit, including the last fractional digit. Tests
also reject one increment over budget, stale and crossed quotes, a missing
held leg despite a viable alternate pair and invalid records after close.
Architecture reported zero inversions, zero unclassified packages, nine
existing islands and none added. No live performance claim follows.
