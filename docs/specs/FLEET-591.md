---
ticket: FLEET-591
scope: synthetic offline campaign
qualification: NOT_PROVED
activation: false
---

# Batch 5 regime and decay diagnostics

From the checkout root, run the stdlib-only module and its tests.

```sh
python3 -S -m research.campaigns.batch5_regime_decay
python3 -m unittest research/campaigns/test_batch5_regime_decay.py
```

`research/campaigns/batch5_regime_decay.py` emits one canonical JSON line
on stdout. SHA-256 including the newline was
`5a0b748dd0df5f188eed33794fba0674dfdc7261974ed1d8c98fa7904035136c`.
`research/campaigns/test_batch5_regime_decay.py` passed four tests covering
the digest, isolated imports with socket and process guards, shift timing,
insufficient and flat samples, provenance and chronology.

## Observed synthetic procedure

Seed 591 uses daily BTC/USD stress fixtures. The control and fade share
160 history days and the next 20 pre-event days. The fade subtracts
2 basis points times the forward day number from the control return.
Each event case uses its immediately preceding 160 days and excludes
recovery. Spread is a slippage proxy only. The monitor compares the latest
up to 20 days with the same number of trailing history days.

| Case | Forward days | Latest monitor verdict | Change in mean daily return (bp) |
| --- | ---: | --- | ---: |
| Control | 20 | HEALTHY | -1.154391 |
| Fade | 20 | DECAY_ALERT | -22.154391 |
| Bear | 120 | STRUCTURAL_BREAK | -259.811576 |
| Chop | 30 | STRUCTURAL_BREAK | 206.875789 |
| Spread | 10 | WATCH | 2.609011 |

The fade first triggered WATCH on day 9 and DECAY_ALERT on day 10.
Spread rose 45 bp. Short samples or zero history variance yield a null
verdict and a limitation. Independently, evals graded 13 pinned extraction
cases with zero failed sources and found no prohibited campaign objective.
These checks exercise detector behavior and fixture conformance only.
They establish no strategy qualification, predictive edge or live result.
