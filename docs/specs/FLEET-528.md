---
ticket: FLEET-528
scope: isolated offline research
activation: false
---

# Frozen portfolio protocol

Before scoring, fix #337 annual resets ($10,000, 2022 through 2026-12-20,
152 preceding bars), D−2 decisions, D open fills and final close liquidation.
A = BTC SMA20/100, B = ETH close BRK150, C = BTC close BRK150 (MIXED).
Run A, B, C, equal BTC/ETH hold, halves AB, thirds ABC, and thirds ABC with
#342 realized_vol_sizing per sleeve (20 simple returns, 40% annual target,
zero at zero volatility, refuse insufficient history). No fitting.
Equal initial dollars each year, drift thereafter. No transfers, netting,
leverage or recycling idle cash. Daily within-sleeve targets floored to bp.
Use #337 receipt floors, $10 minimum, 25 bp taker and 5/10 bp adverse fills.
Sum executed gross divided by total pretrade NAV per execution event.
Mark cash and residual dust. Chain daily returns across resets. Use #337
statistics and one common #337 BTC 60-day lagged regime for paired comparisons.
Pearson correlations of aligned daily net returns. Compare each blend against
each constituent on strictly lower maximum drawdown and at least equal net
return in the combined period at both costs. Descriptive reuse only.

## Reproduction and evidence

Run at checkout root on Linux with cached Go 1.26.12 modules and Python
3.11+. Set GELT_519_CACHE to the private #337 cache containing 0.json
and D to an existing private directory outside Git. In linked worktrees
export GIT_DIR=$(git rev-parse --absolute-git-dir) and GIT_WORK_TREE=$PWD
if Go detects an enclosing repository.

```sh
export GOTOOLCHAIN=go1.26.12 GOFLAGS=-p=2 GOMAXPROCS=2
go test -p 2 ./research/portfolio
python3 -B -m unittest discover -s research/portfolio
for run in first second; do
  flock /tmp/zack-gelt-heavy-tests.lock python3 -IBS research/portfolio/run.py "$GELT_519_CACHE" "$D/$run"
done
diff -qr "$D/first" "$D/second"
cmp "$D/first/multi-strategy-portfolio-report.md" docs/research/multi-strategy-portfolio-report.md
```

research/portfolio/main.go compiles v3 and sizes actual capital with big.Rat.
run.py verifies #337's pin, aggregates exact fractions and renders the
[report](../research/multi-strategy-portfolio-report.md) and private
leaderboard.json. It uses gelt-benchmark-leaderboard/v1 with 84 rows,
12-place decimal curves, mean_cash_weight and pairwise correlations
(null for undefined). Times are UTC half-open. Outcomes compare against
Hold. No bars, dated targets or exports go into Git.

main_test.go covers lag, isolation, rounding, costs, dust and v3 parity.
test_run.py covers regimes, continuous peak, correlation and repeatability.
All 36 single-book rows matched #337 on six summary metrics, including
turnover. ETH regime attribution differs by design under the BTC clock.

- JSON SHA-256 `042540c1026ae71d255274e0d8b11414311e9dc0d4d18430ef2b1815d70912e3`
- Markdown SHA-256 `4214e2c7821bd4cdad700a44a9ee7afc81cbbb3fedb365e14529d336d27e8e54`
