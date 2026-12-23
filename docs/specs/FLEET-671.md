---
ticket: FLEET-671
status: NOT_QUALIFIED
scope: retrospective offline Train+Val only
base: 5fca71cc3b5d27c0301c2f9a85a9dd05542d3e5d
tier3_locked: true
---

# Batch 9 preregistration

Freeze before scoring. No search or subsequent rule changes. Files are
this document and research/campaigns/{batch9_barbell_500_trainval,
test_batch9_barbell_500_trainval}.py. Reuse Batch 8 preflight, Batch 7
directory and venue pins. The macro manifest requires false for holdout
materialization. The two exact legacy airlocked crypto manifests omit
that field. Accept that omission only with those authenticated manifests
and exact Train+Val inventories, reject any materialized flag. Never
inspect any holdout location. Verify all hashes before decoding bars.

- Common UTC dates [2023-03-05, 2025-09-11). Start flat at $500 excluding
  owner BTC. Keep $50 inert. Independent ETF/crypto caps 225/225 (primary),
  270/180, 450/0 and 0/450. No replenishment or cross-funding.
- Preserve Batch 8 ungated 120-session rotation, every fifth ETF session
  from the first 2021 session. Pre-window ETF history for signals only.
  SPY excluded. Crypto waits 56 completed bars, then selects one of BTC
  and ETH by strongest strict 55-close breakout. Exit below prior 20
  closes, no same-day reversal. Prior closes only, lexical tie breaks.
- Next available instrument open, fractional units, inside-cap entry
  fees. ETF 5/5 and crypto 15/25 bp times 1, 2, 3. Minimum entries 100/150,
  deadbands 25/50 on new exposure. No same-name resizing. Full exits
  override bands, fail the run on any gross exit below $10. At least
  one session between entry and exit. Liquidate at last available open.
  Mark post-cost at opens, carry last ETF mark on closed days. UTC date
  alignment is descriptive, not simultaneous executable prices.
- Count transitions into equity <=425 and equity <=85% of running peak
  independently, including equality. Record every date. Audit only,
  continue the counterfactual path without enforcing a halt. Report worst
  peak loss over up to 30/60 calendar intervals, and overall drawdown.
- Pearson on adjacent daily simple returns and on running percentage
  drawdown levels, null for flat series. Compute exact signed moments,
  display correlations truncated toward zero to six decimals. Returns and
  losses in percent to six decimals, exact rational values in JSON.
  Compare Coinbase and Alpaca portfolio daily returns at each stress.
  Use Batch 8 concordance thresholds on each allocation with crypto
  (>=160 intervals, >=15 secondary crypto sides, >=80% active crypto
  position agreement excluding mutual cash, >=0.8 base portfolio return
  correlation, positive secondary portfolio daily means at all stresses).
  ETF-only venue comparison inapplicable.
- These retrospective results cannot transfer to the FLEET-669 repository
  candidates. Those are independent $10,000 high/low channel books with
  25 bp symmetric fees and 5 bp slip, no combined ETF executor. No host
  state inspected. No qualification, advice, activation or spend.
