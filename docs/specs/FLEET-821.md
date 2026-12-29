---
ticket: FLEET-821
issue: 651
base: ec5016a47dc3be926b50eae504ee57d503e0aa5c
scope: Tier 1 offline indicative spread diagnostics
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
options_live_unlock_usd: "2500.00"
live_allocated: "0.00"
---

# Forward spread stress and close diagnostics

Run the offline operation against a private synthetic tape. No collector,
account, credentials, network, service installation or activation is involved.
Indicative prices cannot establish OPRA coverage, liquidity or actual fills.

```sh
gelt-shadow-fleet -op options-forward-stress \
  -dir /private/captures -observed-at-file /private/clocks/observed-at.txt \
  -roots SPY -spots SPY=101 -cash 500 -fee 0.655 -close-dte 2 \
  -out /private/reports/stress.json
```

Use the [forward ledger](FLEET-814.md) capture format and
[latest observation rule](FLEET-817.md). Supply directories in order and one
clock file per directory for intraday captures. Without clocks the observation
is midnight UTC. Keep the last capture on each UTC date. Require 2–256 consecutive
NYSE sessions, at most 256 captures, 8 MiB per capture and 128 MiB total.
A missing session fails validation. A missing held leg in a recorded session
retains the obligation. Neither case permits interpolation.

## Tier accounting

Validate the original ledger first. Freeze its funded adjacent debit spreads
and scheduled close dates. Preserve its skipped roots separately. For each
multiplier m in 1, 1.5 and 2, subtract (m − 1) × (ask − bid) / 2 from the bid
and add that amount to the ask. All calculations use exact decimals.
Each tier uses its own initial cash. Never replace legs, reenter or roll into
a new contract. The rolls array describes each original pair's disposition.

Apply the existing entry limits of $0.50 and 25% of ask to both stressed legs,
including the 1× tier. Count a spread veto or debit reaching strike width
once per pair in `skipped_wide_count`. Independently count insufficient funding
in `skipped_budget_count`. Reserve the debit and four contract fees within
the lesser of $250 and initial cash, in lexical root order. Entry pays the long
ask less short bid. Marks and exits use long bid less short ask. Each executed
pair incurs two fees. Drag is 50 times the sum of both quoted widths per fill.
It is already reflected in P&L. Marks incur neither fees nor drag.

Choose close DTE from 2 through 44. Roll the deadline back to the last NYSE
session on or before expiry minus that many calendar days. Count a scheduled
close only when the tape reaches its session. A valid close needs both quotes
and sufficient free cash after settling same-session credits. Only an actual
close at exactly two DTE increments `flattened_dte2_count`. A truncated tape
keeps the position open. A Friday close five days before Wednesday expiry
when Monday is a holiday counts as a close and contributes zero to that counter.

Missing, stale, crossed, invalid or nonpositive stressed quotes, impossible
verticals and unfunded closes latch a hold. Report the first reason and clock,
retain open risk and reserves, and leave exit details, aggregate unrealized P&L
and equity null. Count each session with missing held legs once through the
deadline, with per-pair counts as well. Later quotes cannot repair a hold.
Other pairs can still close. No inferred expiration or settlement.

## Receipt and synthetic evidence

Write identical compact JSON plus LF to stdout and an atomic, create-only,
owned 0600 file in a private 0700 directory. Reject unsafe paths, links and
existing outputs. Invalid inputs fail before publication. A ledger or tier
hold publishes the locked diagnostic and exits 1. All locks apply to each tier.

The SPY fixture in `TestForwardStressExactFills` pays $0.655 per leg and
closes on February 19, 2025. Selected output fields are shown below.

```json
[
  {"spread_multiplier":1,"realized_pnl_usd":22.38,"natural_spread_drag_usd":20,"flattened_dte2_count":1},
  {"spread_multiplier":1.5,"realized_pnl_usd":12.38,"natural_spread_drag_usd":30,"flattened_dte2_count":1},
  {"spread_multiplier":2,"realized_pnl_usd":2.38,"natural_spread_drag_usd":40,"flattened_dte2_count":1}
]
```

- `internal/options/forward_stress.go` and `forward_stress_test.go` implement and
  exercise pricing, funding, quote gaps, precision and calendar boundaries.
- `cmd/gelt-shadow-fleet/main.go`, `options_forward_stress.go` and
  `options_forward_stress_test.go` dispatch the isolated operation and exercise
  its entry point, repeated output equality, no-clobber rules and hold receipts.
- Seven focused engine tests and three CLI tests passed with Go 1.26.12 on
  Linux using synthetic inputs. Record the remaining gates and review on the PR.
