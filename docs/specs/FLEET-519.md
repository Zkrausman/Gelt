---
ticket: FLEET-519
scope: private offline historical research
activation: false
---

# Daily benchmark protocol frozen before scoring

Use all completed Alpaca US 1Day bars requested from 2009 through
2026-12-20 inclusive. Coverage inspected before design. Reserve 2021 for
warm-up. Independent calendar years 2022–26 (last ends Dec 20), each
starting flat with $10,000. Report every fold plus compounded contiguous
folds. No fitting. No decision if required data missing, withhold affected
fold and combined score. No substitutions.

At UTC open D use through D−2 close (modeled known one minute after
the bar ends). Liquidate at final scheduled close. Charge 25 bp taker
both ways with 5 or 10 bp adverse prices. No maker fills. Buy fees in
crypto, sell fees USD. Floor net receipts to nine crypto or six USD places,
minimum $10 trade, retain and mark dust. Hold buys once. Binary long
rules are strict close above prior 150 closes (BRK150), seven-day gain
above 20%, positive nine-day change, SMA20 above SMA100, and close
above previous 20 highs until below previous 10 lows (flat at reset).
Vol trend uses SMA rule, daily target min(1, 40% / trailing 20-return
annualized sample volatility), full at zero volatility. Floor weights
to bp. No leverage. Size from pretrade open NAV. Classify days from
lagged 60-day return above +15% bull, below −15% bear, else chop.
Daily marked returns, sample volatility and zero-rate arithmetic Sharpe
annualized on 365, positive-day fraction, peak drawdown magnitude,
sum absolute executed notional over pretrade NAV. Regime returns compound
only assigned days. Retrospective pseudo-OOS, no prospective claim.

## Files and evidence

pkg/backtest/benchmark519/ contains acquisition, offline computation and tests.
docs/research/real-btc-eth-benchmark.md records aggregate results.
docs/specs/FLEET-519.md records this protocol. Keep raw pages and exports
private. No qualification, broker, service, launch or spend authority.

## Reproduce on Linux

Run at checkout root with Python 3.11+, local Go toolchain and cached
modules. Set D to a private directory outside Git containing cache/0.json.
The only accepted page is pinned in benchmark.py. A fresh public download
with `python3 pkg/backtest/benchmark519/fetch.py "$D/new-cache"` is optional
and separate. Even key ordering can change the digest. Never replace the
pin to make a new download pass. No network needed for scoring.

```sh
export GOFLAGS=-p=2 GOMAXPROCS=2
python3 -B -m unittest discover -s pkg/backtest/benchmark519
python3 -B pkg/backtest/benchmark519/benchmark.py "$D/cache" "$D/first"
python3 -B pkg/backtest/benchmark519/benchmark.py "$D/cache" "$D/second"
diff -qr "$D/first" "$D/second"
```

Two full runs agreed byte for byte. See the [report](../research/real-btc-eth-benchmark.md)
for pins, scope and actual refusals. benchmark.py writes leaderboard.json
with 168 scored rows and 72 unproved controls. Identify rows by strategy,
symbol, tier and half-open UTC interval. Metrics use fraction units,
12 decimal places, null for unavailable evidence. Money, comparisons and
compounding use exact fractions. Decimal statistics use 48-digit precision.
evidence.py runs gelt-qualify with diagnostic.json and gelt-books-fixture,
writing gates.json, manifest.json, daily.json and the original unedited
lifecycle.json replay envelope. fetch.py stores raw pages and receipt.json.
test_benchmark.py covers lag, thresholds, gaps, resets, costs, pagination,
retry bounds, pin rejection and repeatability using invented data.

## Private chart export

Each scored row starts with $10,000 at the opening boundary and includes
every subsequent UTC midnight close through the ending boundary. No
subsampling. Annual rows reset cash and peak. Combined rows compound the
same daily returns continuously, keeping their running peak across annual
resets of the simulated books. Chart drawdown is equity divided by running
peak minus one. Its minimum negated equals the positive summary magnitude
at report precision. Unproved rows have no curve.

FLEET-521 accepts at most 512 characters per numeric string. Keep exact
rationals wherever they fit. For the 1,937 longer values (up to 1,133
characters), render the same 12-place decimal precision as the summary.
The private curves-exact.json companion preserves **all** original
rationals by zero-based leaderboard row_index and timestamp. Verify its
bytes against exact_curves_sha256 before use. Only leaderboard.json goes
to the viewer. Neither export belongs in Git.

The 168 curves contain 101,808 marks. Each of the 28 combined rows has
1,816 points. Each year has 28 rows with 366 points in 2022, 2023 and
2025, 367 in 2024 and 355 in partial 2026. All terminal returns and
maximum drawdowns match the original summaries at 12 places. Both
exports retain the frozen accounting and all original outcomes.
