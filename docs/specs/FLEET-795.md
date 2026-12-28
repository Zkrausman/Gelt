---
ticket: FLEET-795
issue: https://github.com/Zkrausman/Gelt/issues/597
base: 6c703d0b192dee0f2c258f6517d80a5a1d8f5c01
scope: Offline one-way spread floor recommendations from synthetic drift audits
tier3_locked: true
holdout_accessed: false
---

# Recalibrating one-way spread floors

Run `gelt-execsim --recalibrate-floors drift.json` on the complete stdout
of [the offline audit](FLEET-785.md). Use a nonempty regular file up to
4 MiB with no final symlink. Success writes one recommendation to stdout.
Invalid evidence exits 1 with a diagnostic and no receipt. The command
never reads stdin, changes settings, applies a halt or places orders.

## Audit contract

Require exactly one UTF-8 JSON object. Keys are case sensitive and unique.
Every bps value is a base-10 string of at most 128 characters and up to
12 fractional places. Exponents, fractions and JSON numbers are invalid.

- Require `fail_closed: false`, positive integer `matched`, nonnegative
  integer `unmatched_shadow`, positive `threshold_bps`, nonnegative
  `median_abs_drift_bps` and a `fills` array of exactly `matched` rows.
  Unmatched intents supply no rows and add no samples.
- Each row needs `symbol`, `side` (buy or sell), and `idempotency_key`
  or a UTC `bar_utc` ending in Z. Optional `strategy_id` scopes the bar.
  Reject reuse of either a key or a strategy, symbol, instant and side
  tuple. Each distinct matched decision counts once for its own symbol.
- Require `fill_bps`, `fee_bps`, `slippage_bps` and their three `abs_`
  counterparts. The absolute values must match the signed magnitudes.
  Fill plus fee must equal slippage within one unit at the twelfth place.
- Reconcile the global absolute median. A producer breach requires
  `reason` = `SLIPPAGE_DRIFT`, `recommend_action` =
  `DEMOTE_SLIPPAGE_DRIFT` and `spread_floor_adjustment_bps` with one
  entry for every observed symbol and no extras. Check each against the
  positive part of its median signed price drift. Otherwise all three
  fields must be absent. The producer compares before rounding, so equal
  displayed threshold and median allow either complete state. Even
  medians allow half a unit at the twelfth place for independent rounding.

## Recommendation policy

Group the validated absolute **total** slippage values by symbol and take
their median, averaging the middle pair for even counts. This uses the
reported precision. Sub-display differences cannot be recovered. Neither
the audit's global threshold nor its price-only adjustments determine
the increase. For example, 15 fills with zero price drift and 11.25 bps
of fee drift add 12 bps. A signed drift of −18 bps has magnitude 18 bps
and can also widen the floor. No sign can lower a floor.

Without existing floors the CLI starts BTC/USD and ETH/USD at 20 bps and SOL/USD, AVAX/USD,
LTC/USD and LINK/USD at 35 bps. The existing 25/40 bps calibration
tiers cover costs including fees. They remain unchanged.

The command keeps no state. For each subsequent audit, pass every
existing floor above baseline, including symbols absent from the new
audit. For example, after BTC rose to 50 and LINK to 87, run

```sh
gelt-execsim --recalibrate-floors next.json --current-floor-bps BTC/USD=50 --current-floor-bps LINK/USD=87
```

Each argument accepts one distinct symbol and a positive whole number.
Omitted symbols start at baseline. Go callers can supply these floors via `CurrentFloorBPS` and a
`MaxFloorBPS` cap (zero defaults to 200). Reject unsupported symbols,
floors below baseline and caps below any baseline or existing floor.

| First applicable condition | Action | New floor |
| --- | --- | --- |
| Fewer than 15 matches | HOLD_INSUFFICIENT_SAMPLES | Current |
| Median at most 10 bps | HOLD_WITHIN_THRESHOLD | Current |
| Current plus ceiling of median reaches or exceeds cap | CAPPED_HALT_RECOMMENDED | Cap |
| Otherwise | RAISED_FLOOR | Current plus ceiling of median |

The receipt has `schema` = `gelt.execsim.spread_floors.v1`,
`max_floor_bps` and six `floors` in the order above. Each includes
`symbol`, integer `matched`, `current_floor_bps`, `new_floor_bps`
and `action`. Only observed symbols include `median_abs_drift_bps`.
WireDecimal strings preserve whole floors and 13-place median midpoints.
No decision identities appear in the receipt.

## Files and verification

- `internal/execsim/recalibrate.go` and `recalibrate_test.go` implement
  and exercise reconciliation, sample gates, exact medians and caps.
- `cmd/gelt-execsim/main.go` dispatches to `recalibrate_cmd.go`.
  `recalibrate_cmd_test.go` runs synthetic producer output through the
  command, checks deterministic replay and rejects malformed reports.
- This specification is `docs/specs/FLEET-795.md`.

Run `go test -p 2 -count=1 ./internal/execsim ./cmd/gelt-execsim ./test/archcheck`.
A compiled synthetic run matched 75 fills and ignored one unmatched intent.
BTC and ETH held at 14 and 1 matches. SOL rose to 47 bps on fees alone,
AVAX capped at 200, LTC held at exactly 10 bps drift and LINK held at zero.
A duplicate key exited 1 with empty stdout. Linux strace recorded zero
network calls from both binaries. Architecture reached 49/50 with no
new islands, no inversions and zero M1, M2 or W findings.
