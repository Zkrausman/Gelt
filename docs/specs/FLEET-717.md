---
ticket: FLEET-717
base: debc48d8023e6f5f33fd7f99467c0b88e84aa2dd
scope: Train+Val
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
---

# Batch 22 · Chandelier exits and ETF switch hysteresis

## Frozen protocol

Only use the Batch 11 loader for trainval-coinbase-1d-pre20250911,
trainval-alpaca-1d-pre20250911 and trainval-macro-etf-6-1d. Validate
the two derived manifests against Batch 7 source hashes, the Batch 8
macro pin and session digest, private modes and all exclusive bounds
before reading payloads. Verify content pins, OHLC and aligned timestamps.
No access to earlier overlapping catalogs or Holdout. No network, orders,
owner BTC, external inputs, optimization or qualification.

- Run the common 921-day 2023-03-05 through 2025-09-10 UTC clock at
  both venues. Use independent $225 sleeves plus $50 idle. Freeze
  Batch 20 taker costs (25 bp crypto and 5 bp ETF each way) at 1×, 2×
  and 3×. Buy inside the fee-inclusive cap and current sleeve cash.
  Keep $150/$100 buy floors, $50/$25 deadbands, $10 exit guard and
  final open liquidation. No same-name resizing or cash transfers.
- Decide from completed closes. Fill at the next open or one further
  available open of the same market. Carry ETF marks across closures.
  Compare every case to the unscaled Batch 20 crypto_55_20_volcap +
  macro6_lowvol_60 control with the same clocks and fees.
- Keep the strongest strict BTC/ETH 55-day breakout and require the
  population SD of 20 completed simple returns strictly below 4%.
  For crypto_55_chandelier_volcap track the highest close starting on
  the actual entry day. Exit at or below that high less k times the
  simple mean of 20 completed true ranges. Include the signal close
  in both terms. True range is max(high, prior close) less min(low,
  prior close). Do not queue another order during a pending transition.
- For macro6_lowvol_hyst5 use the Batch 14 positive 120-session gain
  divided by 20-session return volatility across QQQ, SMH, XLE, GLD
  and TLT. Exclude undefined scores. A positive incumbent stays unless
  a challenger strictly exceeds its score by the margin. Square the
  factor when comparing the stored squared scores. Use actual holdings
  at decision time and alphabetical ties for new positions.
- Separately enable a defensive alternative only when none of QQQ,
  SMH or XLE has an eligible score. Then use only positive 60-session
  GLD/TLT gains with the same relative switch margin, otherwise cash.
- Cross k = 2.4, 2.7, 3.0, 3.3, 3.6 with margins 4%, 4.5%, 5%, 5.5%,
  6% and fallback off/on. Add every one-sleeve substitution and the
  fixed control. Report all 66 configurations. For each fallback state
  exclude only k = 3 and 5% from its 24-neighbor denominator.
- Audit episode starts at equity <= $425 and peak drawdown >= 15%.
  Continue marking after a breach. Count completed crypto trips and
  ETF symbol changes including cash, once per rotation. Report annual
  rates over elapsed days and maximum trailing 365-day counts. Check
  30/60 limits separately from breaker stability. Require no episodes
  and DD strictly below 15% for stability. Intersect across 12 cases.
- Slice every continuous path into 737 overlapping calendar six-month
  intervals. Preserve cash and positions, reset the local high, report
  lowest net and largest DD separately with earliest ties. Count slices
  reaching either breaker. For 2022 carry each standalone ETF path from
  the full pinned history and compare 2021-12-31 to 2022-12-31 marks
  with $275 idle. No synthetic December exit or 2022 crypto claim.
- Use fractions.Fraction throughout. Compare before truncating displays.

## Completion

The protocol through “Compare before truncating displays.” was written
before scoring, SHA-256
`99b0bbbcd3191c5177f1edb758cc25c866688f597059e38d34f01617724cb0a8`.

All 792 common paths remained inside both breaker limits. No rolling
slice breached. Maximum observed DD over the entire grid was 13.329808%.
All turnover checks passed. The k = 3 and 5% center beat baseline net in
nine cases, with larger DD in all twelve. At 2× next-open fills the
combined account returned 83.99% on Coinbase and 108.25% on Alpaca
against 91.81% and 96.25% respectively. The venue and lag dependence
precludes claiming a consistent improvement.

The margin cut ETF changes from 53 to 43 without extra lag, but raised
them to 57 with one extra session. The decision compares against the
incumbent before the pending fill, so pending switches can reverse.
The defensive alternative left common center results unchanged. In
2022 at 2× and zero extra lag, the standalone ETF control returned
15.83% with 14.44% account DD. Margin alone returned 13.25% and
defense returned 13.42%, each with 14.13% DD. All three had zero
breaker episodes. No historical result grants trading authority.

## Files and verification

- `research/campaigns/batch22_chandelier_hysteresis_trainval.py`
  and `research/campaigns/test_batch22_chandelier_hysteresis_trainval.py`
  implement the offline CLI, renderer and synthetic and aggregate checks.
- `research/agent_discover/intake_cards.py` and
  `research/agent_discover/test_intake_cards.py` register the tested rules.
- This spec, the [ledger](../research/HYPOTHESIS_LEDGER.md),
  [report](../research/batch22-chandelier-hysteresis.md) and
  [aggregate JSON](../research/batch22-chandelier-hysteresis.json)
  complete the eight files. No raw bars are included.

```sh
python3 -m unittest research/campaigns/test_batch22_chandelier_hysteresis_trainval.py research/agent_discover/test_intake_cards.py
python3 -m research.campaigns.batch22_chandelier_hysteresis_trainval
```

23 focused tests plus 31 Batch 18/20/21 regressions passed. All twelve
common controls including their worst slices matched Batch 20. All six
2022 ETF controls matched Batch 18. The renderer reproduced the Markdown.
Two CLI runs produced identical JSON, SHA-256
`227f2a5102153c4a6d8d7e7c18df8bacab63159a4b4a8b66bea31092a4df0aff`.
