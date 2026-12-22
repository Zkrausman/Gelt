# Six-coin shadow roster

**NONE_QUALIFIED** · 0 additions · Tier 3 locked

No strategy cleared the evidence requirements for its campaign. AB is a
benchmark. A detector state does not qualify a strategy.

| Campaign | Evidence | Decision |
|---|---|---|
| [3 · Daily rules](batch3-cross-asset-campaign.md) | 60 scored, 38 fragile spikes, 22 mixed | Zero selected. No rule met the cross-asset and time-block robustness requirement. |
| [4 · Ensemble](batch4-real-ensemble-report.md) | 365 days, four trials and AB, three costs | The overlay lost to AB on both Sharpe and drawdown at every cost. Venue coverage also failed. |
| [5 · Decay](batch5-real-regime-report.md) | Six historical asset monitors at three costs | All 18 forward returns were negative. No independent strategy-selection test. |

## Where the ensemble failed

At 1×, the hourly sleeve lost 43.15% over 230 executed sides. Rotation
lost 25.15%. The overlay earned 0.89% against AB's 35.93%, with a Sharpe
of 0.185 versus 1.498 and maximum drawdown of 27.57% versus 13.67%.
At 2× and 3× the overlay lost 10.86% and 18.72%.

Family PBO was below 0.5 at each stress. That alone cannot establish an
advantage. Family and overlay SPA and White reality-check p-values were
1.0 throughout. No trial reached DSR 0.95 or Bonferroni-adjusted p ≤0.05.
At 1× the overlay's DSR was 0.193 and adjusted p was 1.0.

Matching Coinbase and Alpaca closes showed high return correlations on
the available observations, but SOL had only 425 of 517 daily matches.
Every hourly series lacked matches. BTC alone missed 3 of 12,408 hours.
We excluded missing observations and never joined returns across a gap.
These checks do not establish executable prices or fill quality.

## What the monitor can tell us

All six daily series matched for all 320 days in Batch 5. At base costs,
forward returns ranged from −31.18% for BTC to −8.83% for LINK. BTC first
reached WATCH on 2026-12-05. All six ended HEALTHY, which means the
detector did not signal a continuing break relative to its own history.
That history was already losing money. The fixed cost model cannot detect
changes in realized execution costs.

## Prior exposure and limits

The [frozen plan](../specs/FLEET-634.md) uses one Coinbase catalog and a
separate Alpaca reference. Batch 4 shares 341 scored days with Batch 3
validation and no days with its holdout. Batch 5 falls entirely in that
previously evaluated holdout. Neither supplies independent confirmation.
The windows differ, so their returns must not be pooled. No holdout
selection, proxy history, live promotion, allowlist change or order follows.
