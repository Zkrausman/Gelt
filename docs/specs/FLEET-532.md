---
ticket: FLEET-532
scope: offline daily research and retrospective qualification
activation: false
---

# Daily v4 research protocol

The [report](../research/v4-corpus-qualification-report.md) and
[JSON](../research/v4-corpus-qualification-report.json) cover the 17 and
9 rows of the two pinned public sweeps. The ledger is a manual translation
keyed by digest and line, with the two FLEET-523 packets checked separately.
Unmatched rows terminate at representability. No guessing exits, trading
XMR on ETH, fitting a grid, or training an extractor. Missing provenance,
different timing, zero carry and proxy venues leave native evidence
NOT_PROVED even if an adaptation passes. Historical observations overlap
past research and predate some papers. No prospective or execution claims.

## Contract

New files in pkg/rules are v4.go, walk.go and v4_test.go. CompileV4 accepts
only explicit daily Alpaca LONG BTC/USD or ETH/USD packets like this one.

```json
{"schema":"crypto-rules/v4","venue":"alpaca","symbol":"BTC/USD","timeframe":"1d","position":"LONG","cash":"zero","stop_bp":3500,"signals":[{"kind":"rsi14","n":30,"m":55}]}
```

Each distinct vote contributes 0 or 1 divided by the number of votes
(1–32). No leverage or shorts. All windows use completed UTC bars.
A day labeled D starts at 00 UTC. Known is the first usable midnight
after completion, D+1 or D+2. The pinned page lacks publication times.
Model D+2 throughout, so at D open only through D−2 enters the signal.
Open and low on D are execution inputs only. Assume simulated fills
known before the next open independently of historical bar delivery.

- rsi14 uses n as strict entry ceiling and m as inclusive exit floor.
  Seed average up and down changes over 14 deltas. Then update each
  average by 1/14 of the innovation. Flat seed scores 50. Gains only
  score 100 and losses only score zero. Positive stop_bp requires a
  sole RSI vote. Trigger at or below slipped entry times (1 − bp/10000).
  Sell at the worst observed daily low less sell slippage even on a gap
  or entry day. No same-day reentry. Reset the latch after a stop.
- sma tests fast n strictly above slow m. sma_cross and ema_cross use
  the FLEET-523 sign transitions and arithmetic seeds. log_ma_spread
  tests positive log deviation from the inclusive n-day mean of logs
  exactly by comparing the nth power to the product. Equality is flat.
- momentum tests positive n-day return. breakout requires a close above
  n previous closes. channel enters above n previous highs and exits
  below m previous lows. Unused m must be zero.
- cash must be zero or dated. Dated requires one CarryV4 per scored day
  in sequence, e.g. {"Day":"2025-01-02","Known":"2025-01-01","Return":"0.0001"}
  as a synthetic schema example. Supply daily simple cash returns known
  by the open, already converted under the source day-count convention.
  No filling gaps. Apply only to fully flat days after open trades.
  No interest on intraday stop proceeds or fractional idle balances.
  Only synthetic tests exercise dated input. No authorized matched
  historical T-bill series was present.

## Rolling gate

WalkV4 uses half-open calendar indices. Reserve 365 trailing days for
fit, purge a one-day forward label, skip configurable embargo (default
7), then use 254 fresh warm-up bars and test 365 days or remaining tail.
Advance by 365. All parameters are fixed, so no estimator reads the
fit interval. Reset indicator state before warm-up and start each test
flat with $10,000. Execute the warmed target, liquidate on final close,
compound test returns only. Reject incomplete coverage. Use FLEET-519
fees, rounding and $10 minimum with adverse 5/10/15 bp. Failure to
enter or fully liquidate invalidates replay. Go uses exact big.Rat
and big.Int. Python uses Fraction and decimal display. Binary floating
point is confined to offline inference and diversification diagnostics.

The 19 distinct candidates are two crossovers, one RSI stop, five SMA
levels, ten log means and one eight-vote blend. Costs and folds are
paired diagnostics. Neither fixed control competes. N_trials covers
this family only. Prior grids and unknown author search invalidate any
global significance interpretation. Use all base daily Sharpes, with
dispersion floored at 1/sqrt(T−1), times the expected maximum standard
normal approximation weighted by 1−EulerGamma and EulerGamma at quantiles
1−1/N and 1−1/(eN). Evaluate the probabilistic Sharpe against that hurdle
with skew and non-excess kurtosis adjustment and separately Bonferroni
adjust the one-sided zero-Sharpe tail. These are iid approximations,
sensitive to autocorrelation and trial dependence.

Require DSR ≥0.95, adjusted p ≤0.05, annual gross turnover ≤24 NAV,
positive compounded return at all costs and coverage of all three
60-day asset regimes (above +15%, below −15%, otherwise chop, through
D−2). Regime returns compound only the tagged base days. Require defined
Pearson correlations with BTC SMA20/100, ETH BRK150 and their daily
equal-weight return average. Require positive reduction in annualized
sample volatility replacing 10% of that average with the candidate.
This is an attribution diagnostic with no added rebalancing costs.
Veto a digest-bound FLEET-527 FRAGILE_SPIKE where available. The prior
calendar differs. No minimum turnover or statistical ranking.

## Reproduction

New research/intake files are v4/main.go (stdin bridge), v4_math.py
(exact independent oracle and fills), v4_gate.py (statistics),
v4_corpus.py (translation and generation) and test_v4.py. Run from
the checkout root with cached Go modules and private FLEET-519 CACHE
containing 0.json. OUT must be fresh. No acquisition or paid calls.

```sh
export GOFLAGS=-p=2 GOMAXPROCS=2
go test -p 2 ./pkg/rules/...
flock /tmp/zack-gelt-heavy-tests.lock python3 -IBS -m unittest discover -s research/intake
flock /tmp/zack-gelt-heavy-tests.lock python3 -IBS research/intake/v4_corpus.py "$CACHE" "$OUT"
diff -u docs/research/v4-corpus-qualification-report.md "$OUT/v4-corpus-qualification-report.md"
diff -u docs/research/v4-corpus-qualification-report.json "$OUT/v4-corpus-qualification-report.json"
```

Every scored weight, carry and stop is cross-checked against Python.
Seven papers have proxy arms, all 19 trials reject, including BTC
SMA7/21. The other 19 papers have no replayable arm. Paid spend $0.
