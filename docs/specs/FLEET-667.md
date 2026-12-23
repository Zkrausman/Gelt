---
ticket: FLEET-667
status: preregistered
scope: retrospective Train+Val only
---

# Batch 8 multi-regime replay

Files are this spec, `research/campaigns/batch8_multiregime_trainval.py`
and `research/campaigns/test_batch8_multiregime_trainval.py`.

## Fixed before input inspection

No tuning, search, qualification or promotion. The full prefix includes
training and previously studied observations. This is descriptive evidence.

* Macro starts in cash at the first 2021 session, using 2020 for history.
  Every fifth session from that anchor, rank QQQ, SMH, GLD, TLT and XLE
  by strictly positive prior close momentum over 20, 60 or 120 sessions,
  lexical ties, otherwise cash. SPY is the buy-and-hold comparator and
  filter only. Each filtered twin requires the last completed SPY close
  strictly above its trailing 200-close mean on decision days. Missing
  history means cash, including early 2021. Charge 5/10/15 bps each way.
  Preserve the 60 switches/year diagnostic.
* For each venue, start BTC/USD and ETH/USD in cash after each member's
  own warm-up (entry length plus one). Use Batch 7 close breakouts and
  breakdowns with 20/10, 30/15 and 55/20. No reversal on exit day.
  Model 15/25 bps entry/exit at 1/2/3x. Require positive net and mean
  at every stress, at most 30 trips/year annualized and rolling, and
  at least 150 bps mean net/trip at 2x on both venues. Require factory
  concordance (160 adjacent intervals, 15 secondary sides, 80% active
  agreement and 0.8 base net correlation, positive secondary daily
  means at every stress). Report both budgets separately.
* Use Batch 7 fractional next-open accounting. Reserve $50 of $500.
  Independent $225 slots or standalone $450, entry fees inside cap,
  retain surplus cash, never replenish losses. Entry floors/deadbands
  $100/$25 macro and $150/$50 crypto. No resizing. Liquidate only at
  final open. Mark post-cost equity at opens. Attribute each year's
  change from prior year-end mark, reset annual drawdown peak to that
  starting equity and divide annual fees by it. Count replacements once,
  include cash transitions and assign full trip returns to exit year.
  Carry positions and decision cadence across years. Never rank variants.
