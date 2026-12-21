---
ticket: FLEET-562
scope: offline daily research diagnostics
schema: gelt.monitor.verdict.v1
activation: false
---

# Forward drift monitor

## Files and use

- `research/monitor/__init__.py` implements the comparison, detector and export.
- `research/monitor/__main__.py` validates JSON and publishes atomically.
- `research/monitor/test_monitor.py` exercises the CLI and planted paths.
- `docs/specs/FLEET-562.md` defines the input and interpretation.

```sh
python3 -m research.monitor --input daily.json --out verdict.json
python3 -m unittest discover -s research/monitor
```

Supply one JSON object with exactly `strategy_id` (nonblank string),
`mode` (`replay` or `live-forward`), `rule_digest` (64 lowercase hex),
`backtest` and `forward`. Both arrays contain one row per completed UTC
day, e.g. `{"bar_ts":"2026-01-01T00:00:00Z","return":0.002,"slippage_bps":5}`.
Use finite daily net simple returns (minimum −1) and finite daily signed
slippage costs in basis points, positive for adverse fills. Use consistent
daily aggregation and units for modeled and realized costs. Missing costs
must not be replaced with zero. Each series must be contiguous, strictly
increasing and midnight Z. A gap between series is allowed. Freeze the
backtest before the first forward day and supply the full held-out prefix
through the desired bar. The caller owns provenance, strategy binding,
completion and the absence of selection leakage. No clock or feed is read.

## Measurements and decisions

A minimum of 160 nonconstant backtest days supplies fixed mean, sample
standard deviation and mean modeled slippage. At least five forward days
are required. `rolling` and `rolling_reference` compare the last min(20,
forward days) rows of each series, with forward minus reference deltas.
Expectancy and slippage are arithmetic means. Hit rate counts strictly
positive days divided by all days. Drawdown duration counts the longest
consecutive streak below the compounded high-water mark, reset at each
window start. Total loss stays underwater. Both the daily and rolling
return z-scores subtract the frozen full backtest mean and divide by its
daily standard deviation. These are standardized effects.

For daily z, initialize all sums at zero on the first forward observation.
Update each as max(0, previous + signed z − allowance). Report from day
five onward, strongest matching verdict first. All thresholds are inclusive.

1. STRUCTURAL_BREAK when either fast sum (+z or −z, allowance 1.5) reaches 11.
2. DECAY_ALERT when the slow loss sum (−z, allowance 0.35) reaches 14.
3. WATCH when that sum reaches 11 or the trailing five-day realized cost
   exceeds modeled cost by at least max(1 bp, 0.75 × absolute modeled cost).
4. HEALTHY otherwise.

`first_observed` records the first bar for each observed nonhealthy
verdict. The latest verdict can recover. No trigger resets the sums.
Hit rate and duration provide descriptive context only. Thresholds are
fixed research heuristics with no calibrated trading significance.

Full-series daily expectancy bounds use the research stats stationary
bootstrap separately per series (95% percentile, seed 562, 2,000 draws,
mean block 10 days). Short or constant forward series have null bounds
and a limitation code. Intervals describe means under local stationarity.
They provide no sequential error guarantee or confidence in a regime label.

## Lifecycle boundary

Extract the `lifecycle_evidence` array as the extra JSON input to
`internal/lifecycle.parseInputs`. Its sole row binds the strategy, mode,
rule digest and last bar to an independently supplied matching fleet state.
Realized five-day and modeled full-history slippage means are decimal
strings. Strategy IDs must encode as UTF-8 without replacement and cannot
equal `live_allocated`, which the lifecycle decoder reserves in all values.
The outer verdict is a separate research document. No trades,
qualification, allocation or stage are inferred. Absent lifecycle fields
remain missing, and the monitor cannot authorize any action.

## Offline evidence

Six focused tests cover invalid chronology and data, confidence limits,
atomic CLI repetition, lifecycle shape and planted changes. After 30 quiet
days, a loss ramp of 4 bp more each day first warned on day 62 and reached
DECAY_ALERT on day 65. A ±4% daily shift triggered STRUCTURAL_BREAK within
five days. Doubling slippage from 5 to 10 bp warned on the fourth day.

With 256 stationary bootstrap paths of 365 days (seed 108, mean block 10,
paired returns and costs sampled from one synthetic Gaussian/uniform
reference seeded 835), 3 paths had any warning and none had a severe
verdict. Tests cap these pathwise rates at 5% and 1% respectively. These
controls describe one synthetic null. A Python contract check reads the
`evidence` struct tags from `internal/lifecycle/input.go` and checks the
serialized keys and identity binding in both modes. It also checks rejection
of reserved and unpaired-surrogate IDs. No live data, Go integration,
promotion or production false-alarm rate was verified.
