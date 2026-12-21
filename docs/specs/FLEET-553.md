---
ticket: FLEET-553
scope: offline hourly crypto rules and synthetic replay
activation: false
---

# Hourly v5 protocol

Only `pkg/rules/v5.go`, `pkg/rules/v5_test.go`,
`research/intake/v5_hourly.py`, `research/intake/test_v5.py`, this spec and
the [Batch 1 report](../research/v5-hourly-unlock-report.md) change.
No v1–v4, lake, dependency, runtime, order or promotion changes.

## Clock and costs

Supply consecutive top-of-hour UTC opens and positive coherent OHLC.
Every bar must be complete by the supplied clock (open + one hour ≤ now).
Known is separate from nominal completion. It cannot precede completion
or exceed now. A consumed close must be available by the following open.
A delayed close therefore invalidates the replay. The synthetic fixture
assumes boundary availability. This historical convention proves nothing
about native publication latency.

Start identifies the first scored open. Warm up all votes on completed
bars and begin flat. At H open use through H−1 close only. Charge 5, 10
or 15 bp adversely on the open and 25 bp taker per side on slipped
notional. Report prices and fees per unit. Dated cash requires a return
greater than −1 per scored hour known by that open, credited only if flat.
Zero cash rejects rates.

## Profile choices

CompileV5 enforces the complete canonical key set exemplified by
`hourlyV5` in the Go tests. Accept one to eight distinct votes with
exact keys `kind`, `n`, `m`. A strict majority targets long, otherwise
cash. Voting continues independently during holds and cooldowns.

- SMA and EMA cross use v4 crossing and seeding with fast and slow
  periods 1 ≤ n < m ≤ 365. RSI14 uses v4 Wilder thresholds
  1 ≤ n < m ≤ 100.
- Donchian enters above the preceding n highs and exits below the
  preceding m lows, 1 ≤ m ≤ n ≤ 365.
- ATR breakout enters above the preceding n highs plus m/10,000
  times the **previous** ATR and exits below the preceding n lows.
  Use n from 1 to 365 and m from 1 to 100,000.
- ATR uses the first high minus low, then true ranges including gaps.
  Seed by a period mean and continue with Wilder smoothing. Period zero
  disables ATR and precludes ATR breakout and nonzero trailing multipliers.
- Sessions gate entries at fill time in [start, end) UTC, wrapping midnight
  and allowing every hour when equal. Minimum hold delays ordinary exits.
  Cooldown permits entry at exit hour plus the configured interval.
- On each held close, ratchet the stop upward to the best high since
  entry less the current ATR times the configured multiplier in 10,000ths.
  A close at or below the stop overrides minimum hold and exits next open.
  No intrabar execution, same-open reversal or forced terminal fill.

## Evidence

`go test -p 2 ./pkg/rules/...` and
`python3 -m unittest research.intake.test_v5` passed locally.
The 200-hour BTC/USD fixture starts 2025-01-01 00 UTC. For hour i
and phase p = i mod 32, close is 1000 + 10 × min(p, 32−p) minus
50 only at p = 17. High and low are close ±4. Open is close −3
plus i mod 7. Start at index 16 with 3-hour hold, 6-hour cooldown,
all hours, Wilder 14 and 2.5× trail. The Python test compares the
full Go trace with an independent rational oracle for this fixed packet.
The separate ETH/USD test holds the entry signal true from t+1
through t+6 after exit at t and verifies the first eligible fill.
