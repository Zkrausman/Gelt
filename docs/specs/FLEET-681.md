---
ticket: FLEET-681
status: NOT_QUALIFIED
scope: descriptive offline Train+Val
base: 6af693e0f8d3aa46fe4aa99f8de68e8bdf99d18d
tier3_locked: true
---

# Batch 13 pullback ETF robustness

Freeze before scoring. Only this spec and
`research/campaigns/batch13_pullback_etf_robustness.py` and
`research/campaigns/test_batch13_pullback_etf_robustness.py` change.
No selection, tuning, holdout, overlapping caches, spending, execution
service, promotion or change to the locked lead.

Use the unchanged Batch 11 cutoff-safe loader and its independent pins,
inventory, modes, provenance, digest, finite OHLC and timestamp checks.
Macro-6 has 1,288 sessions from 2020-07-27 through 2025-09-10.
Use daily UTC open marks, carry through closures, start flat, keep $50
inert and exclude owner BTC. Standalone cap $450. Fees inside each cap.
All calculations use Fraction. Truncate displays toward zero to six decimals.

## Frozen protocol

- Batch 12 pullback_etf without changes. SPY strictly above SMA200,
  weakest non-SPY 10-session return <= -3%, lexical ties. Exit at
  close >= SMA10 or 20 sessions held. Minimum one session, no same-open
  reentry. ETF fees 5/5 bp at 1/2/3×, floor $100, deadband $25. Full
  exits override bands. Reject gross exits below $10. Flatten at final open.
- Compare normal next-open fills with one additional ETF session of
  delay on both entries and exits. At session i use the decision for
  i-lag with closes strictly before i-lag and entry index shifted back
  by the same lag. No pre-window pending orders. Final liquidation overrides
  delay. Compare unlagged standalone marks, sides and fees with Batch 12.
- Full history includes cash warmup. First eligible opens after 200
  closes are 2021-05-12 and the next session respectively. Last open
  is liquidation only. Report annual returns linked from previous year-end
  equity, intra-year maximum drawdown from that starting mark, eligible
  sessions and sides. Never reset the book. Attribute Batch 9 $425 and
  15% peak episode entries by date using continuous portfolio history.
- Separately restart flat on the 921 UTC dates [2023-03-05, 2025-09-11)
  with prior ETF closes for signals only. Compare both standalone lags
  against each unchanged same-cost Batch 9 225/225 + $50 lead using
  Batch 11 exact daily and running drawdown Pearson correlations.
- Only the fixed 125/100/225 + $50 diagnostic on this common window,
  normal timing at each stress, both venues. Reuse Batch 9 120-session
  ETF and 55/20 crypto simulations, including crypto 15/25 bp costs and
  $150 floor. Record actual sides, pullback refusals, net and maximum
  DD deltas in percentage points against the lead. The $100 sleeve has
  less than $100 available after fees. Count each eligible flat entry
  rejected by the sizing rule. Leave blocked capital idle. No top-ups.
