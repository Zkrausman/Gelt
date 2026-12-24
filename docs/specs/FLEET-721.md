---
ticket: FLEET-721
title: "Batch 23 — BTC entry gate and bounded inverse-volatility split"
pillar: A
risk: routine
base: 1e5d6b721437e29e0dc01af8d98587102d791736
scope: Train+Val
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_accessed: false
---

## Question and frozen comparison

Does a BTC macro filter on ETH entries or risk-based allocation of a
fixed $450 reduce drawdown without sacrificing net return? Compare each
change alone and both together with the Batch 22 fixed $225/$225 control.
Leave the $50 reserve, control signals and cost model intact. The gate
changes entry eligibility only. The split changes funding only. Earlier
SPY scaling adjusted an ETF cap without redistributing the budget.
Neither new rule revisits the original `f8dc7ebc` qualification failure.

## Implementation and limits

- `research/campaigns/batch23_btcgate_invvol_trainval.py` runs the
  [frozen protocol](../research/batch23-btcgate-invvol.md). Use the
  cutoff-safe Batch 11 reader with Batch 7 source and Batch 8 macro
  pins. Check calendar identity before scoring. No arguments, networking,
  data discovery, order route or writes by the entry point.
- Evaluate BTC SMA off/80/90/100/110/120 and sleeve risk window
  off/16/18/20/22/24 at both venues, three fee levels and two delays.
  Compute risk from the corresponding unmodified sleeves, with equal
  warm-up caps. Use exact Fraction arithmetic and squared comparisons
  to implement the inverse standard deviation split in whole cents.
  The ETF target rounds down and crypto receives the remainder.
- Reallocate only on common opens outside drawdown. Conserve cash plus
  positions plus charged fees exactly at every step. Keep the $150–$300
  bounds on targets, $150/$100 crypto/ETF buy floors and $50/$25 bands.
  Preserve ordinary exits and liquidate at the last common open.
  Check drift against the deadbands even at an unchanged target. A
  synthetic price increase from $2.10 to $2.70 after a trim to $150
  requires a second trim of $300/7 at a new high.
  Reconstruct the control independently and require equality at every
  mark. Recheck central episode counts with a second implementation.
- `research/campaigns/test_batch23_btcgate_invvol_trainval.py` exercises
  synthetic vetoes, equality, delayed exits, cap arithmetic, unfunded
  signals, transfer limits, fees, drawdown freezes, inclusive breaker
  thresholds, alignment and the frozen aggregate comparisons.
- `research/agent_discover/intake_cards.py` registers both signatures,
  aliases and the tested windows. `research/agent_discover/test_intake_cards.py`
  checks rejection in feature and requirement positions and preserves
  unrelated missing primitives as tooling gaps.
- `docs/research/batch23-btcgate-invvol.json` contains the derived
  matrix with pins and zero-based window indexes. The companion
  `docs/research/batch23-btcgate-invvol.md` explains the paired cases.
  `docs/research/HYPOTHESIS_LEDGER.md` records the result for intake.
  This file is the completion report.

## Observed results and verification

The 921-day common history ends before 2025-09-11 UTC. All 12 fixed
cases matched Batch 22. The BTC filter had no effect on the two ETH
entries per path. The central split reduced maximum drawdown in all 12,
raised gross turnover in all 12 and raised net in five. No H/P trips
occurred across 432 paths or their 737 overlapping windows. No tuning,
selection, out-of-sample inference, promotion or activation.

From the repository root on Linux with Python 3.14.4, run

```sh
python3 -m unittest research/campaigns/test_batch23_btcgate_invvol_trainval.py research/agent_discover/test_intake_cards.py
python3 -m unittest research.agent_discover.test_intake_cards research.campaigns.test_batch18_volcap_lowvol_plateau_trainval research.campaigns.test_batch22_chandelier_hysteresis_trainval -v
python3 -m research.campaigns.batch23_btcgate_invvol_trainval
```

The focused run passed 28 tests. The regression run passed 30 including
the shared intake suite. Two independent module runs produced identical
standard output matching the committed JSON byte for byte. Its SHA-256
is `1749781497d51d4b90699cc338ed360dbfbc0cb14481663093da4374ce96e096`.
Only aggregate evidence is published. No private bars or credentials
are required by the synthetic and published-result tests.
