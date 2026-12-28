---
ticket: FLEET-809
issue: 631
scope: Batch 39 pre-cutoff screen and repository-only forward shadow companion
batch_width: 4
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_materialized: false
---

# Batch 39 protocol

Freeze these four rules before opening prices. Change only ETF-to-ETF
rotation in the frozen lowvol-capped-core InvVol lead.

| ID | Completed ETF sessions since entry | Minimum score improvement |
|---|---:|---:|
| baseline_1d | 1 | 0% |
| min_hold_5d | 5 | 0% |
| score_margin_25pct | 1 | 25% |
| min_hold_5d_margin_25pct | 5 | 25% |

Rank on completed closes with the existing 120-session gain squared
over 20-return variance and alphabetical ties. Compare the scores
directly, including equality at 1.25 times the incumbent score.
Count from actual fills. A resize does not restart the holding period.
Cash signals exit immediately. A failed SPY 200-session gate on the
winner goes to cash. A vetoed incumbent cannot be retained against an
eligible challenger. The shared post-cost $425 or 15% drawdown latch
takes precedence, with liquidation at the next available open and no
reentry. Close on the last observation. Keep the $225 ETF budget
ceiling, $50 reserve, signed variance 28, VolCap and InvVol 20 unchanged.

Reset $500 per window, venue, rule and stress. In calendar 2022 trade
only ETFs, leaving $275 idle. Use earlier sessions for warmup only.
For 2023-03-05 through 2025-09-10 replay Coinbase and Alpaca separately.
Multiply the existing 5 bp ETF and 25 bp crypto per-side rates by 1, 2
and 3. Report both changes of holding including cash and direct ETF
rotations. Measure ETF fees on every side. Compute net and maximum
drawdown on the total account. Use Batch 38 Calmar (one year or 921/365
years, annual growth truncated to 30 decimal places for fractional
powers, null at zero drawdown). Subtract matched controls before display.

## Files and constraints

- `internal/barbell500/etf_hysteresis.go` and its test contain the four
  rules, full-size replay, parity guard and exact differences.
- `cmd/gelt-shadow-fleet/{operator,etf_hysteresis}.go` and their tests
  isolate the operation, reject extra flags and exercise the CLI.
- `ops/fleet/systemd/{gelt-shadow-barbell,gelt-barbell-lifecycle}.service`
  add fixed and inverse companion receipts and separate daily evaluation.
  Preserve default flags, output names, isolation and private replacements.
- `ops/fleet/{healthcheck,options_audit_health}.py` pin the templates.
  The latter checks companion hashes, generation and caps alongside v1.
  `test_barbell_healthcheck.py` and `test_capped_core_companion.py` in
  the same directory exercise shell expansion and publication failures.
- This spec and `docs/research/batch39-etf-hysteresis.{md,json}` record
  the protocol and results. No fitting, qualification, deployment,
  activation, broker access, credentials, spend or host changes.
