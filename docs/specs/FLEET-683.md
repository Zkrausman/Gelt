---
ticket: FLEET-683
status: NOT_QUALIFIED
scope: descriptive offline Train+Val
base: 19cda0dbfe6b51a10ca7ad83c6c2c8972ad8dd83
tier3_locked: true
---

# Batch 14 defensive ETF rotations

Freeze before scoring. Only this report and
`research/campaigns/batch14_defensive_crisis_etf_trainval.py` and
`research/campaigns/test_batch14_defensive_crisis_etf_trainval.py` change.
No tuning, selection, qualification, holdout, overlapping directories,
raw bar publication, spending or activation. The lead stays locked.

## Protocol

Use Batch 11 inputs() unchanged. Require the Batch 8 Macro-6 manifest
and session pins and both pre20250911 venue pins and payloads. Validate
headers, private modes, provenance, exact finite OHLC and dates before
simulation. Only the three directories in the input receipts are eligible.
The socket-disabled CLI has no data overrides.

Evaluate every trading session as in Batch 12. Use only prior completed
closes, fractional units and next opens. Repeat with one additional ETF
session of delay for both exits and entries. Never carry signals across
window starts. Cash until enough history. Final open always liquidates.
Break ties lexically. Follow the Batch 8 Macro-6 universe with SPY as
filter only and QQQ, SMH, GLD, TLT, XLE eligible for the two macro rules.

- defensive_regime_gld_tlt_xle requires SPY strictly below its trailing
  200-close mean. Hold the highest strictly positive 60-session return
  among GLD, TLT and XLE. Otherwise cash.
- macro6_dual_60_120 requires both 60- and 120-session returns strictly
  positive. Pick the highest 120-session return or cash.
- macro6_lowvol_60 ranks strictly positive 120-session returns divided
  by 20-session realized volatility. Use population variance of the
  last 20 daily simple returns and compare squared scores exactly.
  Exclude undefined zero-volatility scores. Cash if none eligible.
- Batch 9 inside-cap sizing, $100 ETF entry floor and $25 deadband.
  No same-name resizing, no cross-funding. ETF 5/10/15 bp each way
  at 1/2/3×. Hold at least one session. Full exits override bands and
  reject gross exits below $10. Count each executed change once including
  cash transitions and terminal exit. As in Batch 8, screen both annualized
  and maximum rolling 365-day switches <=60. Report breaches without
  modifying the signal. Annualize over eligible open-to-open intervals.
- Full history [2020-07-27, 2025-09-11) includes cash warmup. Compare
  $450 standalone and $225 ETF sleeve in $500 accounts with remaining
  cash inert. Report sleeve-only and account metrics separately. Measure
  2022 P&L from prior year-end without resetting holdings. Annual DD starts
  at that opening equity. Count $425 and 15% peak episodes continuously
  without halting, as in Batch 9. Carry marks through exchange closures.
- Separately start flat on [2023-03-05, 2025-09-11), using ETF history
  for signals only. Compare standalone and diagnostic (replace the ETF
  leg with the $225 candidate, retain unchanged $225 crypto and $50 cash)
  against same-cost, same-venue Batch 9 225/225 + $50. Only the candidate
  is delayed. Use Batch 11 exact Pearson on daily simple returns and
  continuous drawdown levels. Flag strict DD correlation <0.45. Flat
  correlations are undefined. Store signed numerator_hex divided by
  sqrt(radicand_hex). Percent and correlation displays truncate toward
  zero to six decimals. All calculations use Fraction or integers.
