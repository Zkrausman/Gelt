---
ticket: FLEET-658
status: preregistered
scope: offline Train+Validation only
---

# Batch 7 barbell

Files are this spec, `research/campaigns/batch7_barbell_trainval.py` and
`research/campaigns/test_batch7_barbell_trainval.py`.

## Frozen before scoring

Two hypotheses, one specification each. No search or tuning. Start validation
in cash with training used only for warm-up. Decide from completed closes,
model fractional execution at the next daily open, mark at each open and
liquidate at the final open. Never use the terminal close. Keep $50 of $500
untouched. Give each independent sleeve $225 including entry costs, never
replenish losses from outside the sleeve. Also show standalone $450 scenarios
separately. Report returns and drawdowns on each initial sleeve budget.
Do not combine different sample windows into a portfolio return.

* A, IEX adjustment=all, 2024-07-23 warm-up, [2026-01-05, 2026-07-01).
  Persistent cross-asset momentum may rotate into defensive assets during
  risk weakness. Every fifth session starting at validation open choose the
  strongest strictly positive 20-session close return among IBIT, ETHA, QQQ,
  SMH, GLD, TLT, XLE, else cash. SPY is a buy-and-hold comparator only.
  Charge 5/10/15 bps each side. Limit 60 switches per year.
* B, UTC daily, 2023-03-05 warm-up, [2025-06-15, 2026-03-20).
  Persistent crypto trends may outlast high execution costs. When flat buy
  the strongest BTC/USD or ETH/USD close breakout above the preceding 55
  closes by relative excess. Hold until a close below the preceding 20
  closes, then exit to cash. No same-open reversal. Model 15 bps maker-first
  entry and 25 bps emergency taker exit at 1/2/3x. Limit 30 round trips/year
  and require mean net completed trade at least 150 bps at 2x.
* Lexical tie breaks. No resizing while held. Require proposed buy notional
  at least $100/$150 and outside $25/$50 per-asset deadband for A/B.
  Always permit full exits. Count replacements once and include cash
  transitions for A. Check annualized elapsed time and rolling 365 days.
  Require positive net and mean trade at all stresses. Compare Coinbase
  with independent Alpaca replay using factory active signal and daily net
  concordance thresholds plus per-coin adjacent close returns. Require 160
  common clean return days. Report base open drawdown level Pearson correlation
  only on common dates. No qualification, promotion or execution.
