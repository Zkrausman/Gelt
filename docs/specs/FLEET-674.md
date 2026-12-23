---
ticket: FLEET-674
scope: retrospective Train+Val robustness
status: NOT_QUALIFIED
tier3_locked: true
---

# Batch 10 preregistration

Freeze before scoring. Only this spec, research/campaigns/batch10_barbell_500_robustness.py
and research/campaigns/test_batch10_barbell_500_robustness.py change.
Use the three physically separate pinned Batch 9 inputs through its
Batch 8 preflight only. No alternative paths, holdout access or tuning.
Use [Batch 9](FLEET-671.md) calendars, pins, selection, accounting,
costs and venue thresholds. Score UTC days [2023-03-05, 2025-09-11).
Start flat at $500 including $50 inert, excluding owner BTC.

- Combined equal $225 slots, separately paired with Coinbase and Alpaca.
  ETF 5/5 and crypto 15/25 bp times 1, 2, 3. Fractional units, fees
  inside caps, $100/$150 entry minima, $25/$50 bands, no resizing or
  cross-funding, reject dust below $10. Carry ETF marks on closed days.
- Preserve ungated Macro-6 120-session rotation, SPY excluded. For each
  residue 0 through 4 use (ordinary fill session index minus first 2021
  session index) modulo five. These are trading phases, not fixed weekdays.
  Keep the single BTC/ETH 55/20 close breakout unchanged. Report all five,
  unweighted min/median/max cumulative returns, worst peak loss, and sum
  of episode entries across the five paths per venue and cost. No ranking
  or phase selection. Audit $425 and 15% inclusive crossings independently
  without stopping paths. Include every date and count in JSON.
- Phase zero is the only baseline. For 2023, 2024 and 2025 YTD, attribute
  continuous phase-zero $450 ETF, $450 crypto and combined accounts from
  the prior year-end mark (initial $500 for 2023). Do not reset holdings.
  Correlate the two $225 sleeves' daily simple returns by interval end
  year. Include the first January change. Encode exact Pearson as sign
  and rational square, null for constant series. Display six decimals
  truncated toward zero, including percentages and percentage-point deltas.
- Only phase zero receives lag stress. Compute the same target sequence
  from prior closes and the preceding signal state, starting flat. Delay
  each target by one instrument session (ETF holidays skipped, crypto
  daily), fill at the actual delayed open using then-available capital.
  No pre-window orders. Keep forced terminal liquidation at the last open
  in both paths, discarding targets due then or later. Compare post-cost
  net, drawdown, trip counts and venue concordance with phase zero.
- Use Batch 9 concordance separately for each phase and lag across costs.
  The two markets' opening marks are date-aligned, not simultaneous.
  This is historical sensitivity on reused observations. The independent
  high/low crypto candidates, fees, and operational ETF execution differ.
  No live state inspected, no qualification, advice, spending or activation.
