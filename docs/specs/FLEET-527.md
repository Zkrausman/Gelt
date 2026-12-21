---
ticket: FLEET-527
scope: retrospective offline daily robustness
activation: false
---

# Protocol frozen before replay

Use the exact #337 page and first reproduce #340's entire leaderboard
by SHA-256, including #337 controls. Require exact agreement to all 12
reported places for combined net return and maximum drawdown for every
available center and hold before sweeping. No alternate cache, fitting,
selection, qualification or promotion. Center outcomes already public.

On each asset use Cartesian products excluding the middle pair.

- SMA20/100 level comparison, fast 16/20/24 × slow 80/100/120.
- EMA6/95 crossover, fast 5/6/7 × slow 85/95/105.
- SMA7/21 crossover, fast 6/7/8 × slow 18/21/24.
- BRK150 strict close above N prior closes, N = 130/140/150/160/170,
  excluding 150. Extend the historical prefix for longer breakouts only.

Use #519 accounting and D−2 lag throughout, #523 crossover state and
152-day prefix. BTC transfers only at the cited centers. ETH crossovers
are hypothetical adaptations. Use five calendar folds 2022 through
2026-12-20 inclusive, compounding after flat $10,000 resets and scheduled
liquidations. Compare each center separately at 0, −7, −30, −90 and −180
calendar days applied to **both** endpoints of every fold, preserving
lengths and daily decisions. Recompute warm-up and hold for each shifted
asset and cost. Report shifted center dispersion and paired excess vs
hold. These overlapping histories are neither independent nor prospective.

At each of 5 and 10 bp adverse slippage with 25 bp taker per side,
count strict wins against matched hold using exact combined wealth.
Classify per asset and rule. ROBUST_PLATEAU requires zero-offset center
wins, ≥75% unshifted neighbor wins and ≥4/5 offset wins at **both**
costs. FRAGILE_SPIKE if either cost has ≤25% neighbor wins or ≤1/5
offset wins (including broadly weak rules). MIXED otherwise. Report
neighbor median, extremes and worst peak-to-close drawdown across the
compounded path. No individual grid winner.

## Files and reproduction

Protocol commit `8a22075` predates the replay. From the checkout root
use Python 3.11+, local Go 1.26 and cached modules. CACHE is the private
directory containing #337's 0.json. OUT is a fresh private scratch
directory. No acquisition or network is needed. Only aggregate reports
belong in Git.

```sh
export GOFLAGS=-p=2 GOMAXPROCS=2
python3 -IBS research/robustness/test_run.py
for pass in first second; do
  flock /tmp/zack-gelt-heavy-tests.lock python3 -IBS research/robustness/run.py "$CACHE" "$OUT/$pass" || exit 1
done
diff -qr "$OUT/first" "$OUT/second"
diff -u docs/research/strategy-robustness-report.md "$OUT/first/strategy-robustness-report.md"
diff -u docs/research/strategy-robustness-report.json "$OUT/first/strategy-robustness-report.json"
```

The runner reuses paper_daily.main in temporary storage, paper_daily.signals
for crossover state and benchmark519.trade for every fill. The JSON gives
percentages to two decimal places and paired differences in percentage
points. The Markdown tables summarize the same rows. The test file uses
invented bars for lag, strict comparisons, costs, resets, missing dates,
thresholds, matched holds, reference rejection and repeatable output.

## Evidence

Five synthetic tests passed. Two full CLI runs agreed byte for byte,
including the #340 reference pin and all 16 combined control/transfer
checks per run. SHA-256 for docs/research/strategy-robustness-report outputs

- JSON `92da814327a8b9b201f3b3446b5f5bb066fb9063d9ff5a30f209f768d19a02d9`
- Markdown `ae6ea6afeb618ffc94faf93eda2fbac8caae9b1353f6f1ece4b48287b557a414`

BTC SMA7/21 was a FRAGILE_SPIKE even though its center beat hold.
Only one neighbor won at 5 bp and none at 10 bp. BTC EMA6/95 won
on all dates but only five of eight neighbors won. BTC BRK150 showed
the opposite sensitivity, losing on the two largest date shifts despite
all four neighbors winning. Both were MIXED. SMA20/100 on both assets
and the remaining ETH rows met ROBUST_PLATEAU relative to hold.
Both hypothetical ETH crossover centers lost money at both costs on the
original calendar. None of these labels establishes profitability.
