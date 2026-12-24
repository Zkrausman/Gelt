---
ticket: FLEET-705
base: 798e16e46a7abe5e88643ba691e2be68110cf841
scope: Train+Val
status: NOT_QUALIFIED
tier3_locked: true
route: ROUTE_SHADOW_ONLY
---

# Batch 19 · Entry friction and crisis sizing

## Frozen protocol

Use only the three private Batch 11 inputs shared by Batches 15 and 18.
Authenticate headers, exclusive bounds and payload digests before scoring.
Require the pinned 1,288-session Macro-6 calendar, and both 921-day BTC/ETH
panels from 2023-03-05 through 2025-09-10 UTC. No overrides, network,
Holdout access, live or paper orders, optimization or selection. Use
Fraction arithmetic. Report separate $500 accounts without owner BTC.

### Crypto entry experiment

- Freeze Batch 15 crypto_55_20_volcap signals from completed closes.
  One attempt per flat-to-long transition. Keep the signal position
  independent of the execution book. A missed trade stays in cash until
  another breakout after the signal exits. No chasing, repricing or
  taker fallback. Exit at the next signal exit open or final open.
- Use $225 including fees and $275 idle. Require at least $150 entry
  notional and $10 gross exit. Follow the modeled FLEET-657 fees on
  both venues at 1×, 2× and 3×. Compare next-open taker at 25 bp
  with a hypothetical maker buy at 15 bp. All sales cost 25 bp before
  stress. The limit is 10 bp below the observed open, good for that day
  only. Require the low strictly below the limit, then charge the limit.
  No queue, latency, marketability or actual fee tier is verified.
- For 70%, 85% and 100% conditional execution, run all 20 starting
  offsets of a deterministic accumulator. Add 14, 17 or 20 per crossing.
  Fill one whole order when the total reaches 20 and retain the remainder.
  Crossing counts are causal. Rates are exact across the offsets, not
  promised for any one path. The 100% case is an optimistic sensitivity.
  Mark both books at daily closes after fills. No intraday DD claim.
- Reprice each identical limit-fill path at the taker fee to separate
  the fee effect from missed trades and entry price. Report equal-weight
  phase means, extrema and breaches. Offsets are dependent and do not
  estimate empirical probabilities.

### ETF sizing experiment

- Keep Batch 14 macro6_lowvol_60 selection and next-open trading. At open
  i use the 20 simple SPY returns ending at close i−1. Compare population
  variance to the previous 252 such observations, excluding the current
  one. Ordering variance is equivalent to ordering volatility. Use
  nearest-rank P90 and P99. Full cap through P90, half strictly above
  P90 and quarter strictly above P99. Stay at baseline size until the
  reference history exists. No leverage.
- Use $225 and $450 caps, remaining initial cash inert. ETF fees are
  5 bp each way at 1×, 2× and 3×. Rebalance on name changes or changes
  in target fraction. Include fees in buys. Below the $100 entry floor,
  target cash. Same-name increases need $100 incremental notional.
  Trim on reductions subject to the $25 deadband, with full liquidation
  overriding the band. No daily resize for price drift. Reject dust exits.
- Run from 2020-07-27 through 2025-09-10 including cash warmup, slice
  2022 from 2021-12-31 through 2022-12-31 with carried positions and
  gains, and restart flat on the common 2023–2025 clock with earlier
  closes for warmup. Liquidate at the last available open of each replay.
  Compare each baseline path to Batch 14. Carry opening marks over ETF
  closures. Measure window-relative account net and peak DD. Count
  episodes at equity ≤ $425 and peak loss ≥ 15% without stopping the
  diagnostic path. Require 2022 DD strictly below 10% with zero episodes.

## Completion and evidence

The protocol above was written before scoring. Its original file SHA-256
was `4e5b68dfca991de32be92b3d1d574b1e2fcd0554f5455c272246f6b6f0d52b99`.
The maker and taker fee assumptions come from [FLEET-657](FLEET-657.md).
The bid distance, queue offsets, percentile reference, severe threshold
and scale factors are frozen modeling choices, without venue validation.

All nine Coinbase and eight Alpaca opportunities crossed the limit.
At 2× and 85% conditional execution, repricing the same scheduled fills
at maker fees improved net by 0.82 and 0.75 percentage points respectively,
including the impact on fee-inclusive sizes. Relative to next-open taker,
the mean results instead fell by 8.00 and 8.77 points. Only the assumed
100% sensitivity beat taker on average at every cost. No execution edge
is established. The two venues cover overlapping dates.

At 2× the $225 scaled account had 6.94% 2022 drawdown, down from 14.44%,
with no breaker trips. Its full-period net fell from 57.49% to 43.60%.
At $450, drawdown fell from 22.72% to 11.63% in 2022, above the 10%
target despite no scaled trips. Full-period net fell from 114.97% to
92.63%. The 2023–2025 comparison had lower net at both sizes and all
costs without lowering maximum drawdown. A smaller position, binding
entry floor and greater turnover all affect the comparison. These are
reused Train+Val observations. No strategy was qualified.

## Files and verification

- `research/campaigns/batch19_maker_crisis_alpha_trainval.py` and
  `research/campaigns/test_batch19_maker_crisis_alpha_trainval.py` implement
  the experiment and synthetic tests.
- `research/agent_discover/intake_cards.py` and
  `research/agent_discover/test_intake_cards.py` register the Batch 18
  plateau and capped neighbors plus Batch 19 limit and crisis signatures.
  Existing normalization handles underscores and the crypto prefix.
- This spec, the [report](../research/batch19-maker-crisis-alpha.md)
  and [aggregate JSON](../research/batch19-maker-crisis-alpha.json)
  complete the change. No raw observations are included.

```sh
python3 -m unittest research.campaigns.test_batch19_maker_crisis_alpha_trainval research.agent_discover.test_intake_cards -v
python3 -m research.campaigns.batch19_maker_crisis_alpha_trainval
```

All 26 tests passed. The CLI rejected overrides without a report and
reproduced JSON byte for byte, SHA-256
`f9d2480892af1e078732d9f21a55bc9be4e3ac63840a720924fbca90c95536eb`.
The module's `markdown` function reproduced the report from decoded JSON.
Verified conditional counts on 360 offset paths and 18 paired ETF rows.
All original ETF baseline marks, sides and fees reconciled to Batch 14.
