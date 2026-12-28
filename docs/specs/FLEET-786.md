---
ticket: FLEET-786
issue: https://github.com/Zkrausman/Gelt/issues/583
title: Pre-cutoff orthogonality and cumulative-trial DSR screen
base: 504962ca3575f69b3b7f0bc0303055340e59661e
scope: Offline daily return diagnostics for proposed bench batches
status: NOT_QUALIFIED
tier3_locked: true
holdout_accessed: false
---

## Contract

Run from the repository root with Python 3.12 or later. The CLI reads
one UTF-8 JSON document from standard input. It takes no paths or flags.
It never opens a market data source or discovers a portfolio. Supply only
a frozen, physically pre-cutoff projection.

```sh
python3 -IS research/portfolio/orthogonal_gate.py < frozen-batch.json
```

The library entry point is `research.portfolio.orthogonal_gate.evaluate(packet)`.
It returns the same report as a dictionary and raises `ValueError` for
invalid input. This complete synthetic request demonstrates the wire format.

```json
{
  "trials": 17,
  "batch_width": 2,
  "lead": [
    {"timestamp": "2025-09-08T00:00:00Z", "return": -0.04},
    {"timestamp": "2025-09-09T00:00:00Z", "return": 0.02},
    {"timestamp": "2025-09-10T00:00:00Z", "return": 0.03}
  ],
  "candidates": {
    "example": [
      {"timestamp": "2025-09-08T00:00:00Z", "return": 0.01},
      {"timestamp": "2025-09-09T00:00:00Z", "return": -0.01},
      {"timestamp": "2025-09-10T00:00:00Z", "return": 0}
    ]
  }
}
```

- Supply daily net simple returns in fractional units. A return of `0.01`
  means 1%. Use finite JSON numbers in [−1, 10¹²] with at most 24 decimal
  places after exponent expansion. The library accepts int, float or
  Decimal, excluding bool. Each series has 1–24,000 UTC sessions
  with identical dates in strictly increasing order. The frozen lead
  defines the calendar. Weekends and holidays may be absent from all
  series. The caller must attest that the session list is complete. Use `YYYY-MM-DD` or
  `YYYY-MM-DDT00:00:00Z`. No offsets, intraday times or gap filling.
- Submit 1–6 series keyed by distinct 1–128 character ASCII IDs containing
  letters, digits, period, underscore or hyphen. The optional registered
  `batch_width` includes unscored proposals and defaults to the submitted
  count. Include every reserved attempt through this batch in `trials`
  (cumulative N), consistent with the factory ledger. Require integers
  satisfying submitted count ≤ width ≤ N < 2⁶³. Only width is capped at
  eight. A prior batch does not consume the next batch's eight slots.
- The caller attests the frozen window, net costs, roster and trial counts.
  The screen cannot identify an omitted trial, authenticate a supplied
  lead or enforce a ledger across independent invocations.
- Invalid input exits 2 with empty stdout. This includes any timestamp
  at or after 2025-09-11T00:00:00Z in any series, duplicate keys, unknown
  fields and invalid counts. Validate all rows before returning a width
  decision. The screen never clips a window or silently drops a row.

## Report and decision rules

A valid request exits 0 with one sorted, compact JSON line, including on a
research rejection. Schema `gelt.research.orthogonal_gate.v1` echoes
`trials`, `batch_width`, `days` and inclusive `start` and `end`. Width
above eight or more than six submitted series yields
`REJECT_BATCH_TOO_WIDE` with an empty candidate map. Otherwise keys under
`candidates` identify each individual result.

1. Compute signed Pearson and Spearman correlations on the full window
   and again on days when the lead closes strictly below its running peak.
   Start at initial capital, include the first loss and all underwater
   rebounds, and exclude an exact recovery. Use integer products relative
   to the last peak for the day mask. Recompute tied midranks inside each
   window. All four values must be strictly below 0.35. The signed rule
   allows negative hedges. Compare integer cross-products before display
   rounding. A constant series or fewer than two usable observations
   produces null correlation and fails closed as `REJECT_CORRELATED`.
2. Start two independent $225 sleeves and idle $50 cash. In the control
   both sleeves compound the lead. In the mix one compounds the candidate.
   No rebalancing or extra costs are assumed. Track each portfolio's own
   peak from $500 with 64-digit decimal arithmetic. `max_drawdown` reports
   positive loss fractions for `control` and `mixed`, plus `delta` equal
   to mixed minus control. Negative means improvement. This diagnostic
   has no additional veto threshold.
3. Use the daily zero-rate Sharpe, sample standard deviation, population
   skewness and non-excess kurtosis convention from
   [FLEET-532](FLEET-532.md). For T days, use the larger of sample
   dispersion among defined submitted Sharpes and 1/√(T−1). Only the
   current submissions supply dispersion. Cumulative N sets both quantiles,
   including when only one series is available. For N=1 the hurdle is zero.
   Otherwise, with γ the Euler–Mascheroni constant and Φ the normal CDF,

   ```text
   hurdle = σ [(1−γ) Φ⁻¹(1−1/N) + γ Φ⁻¹(1−1/(eN))]
   V = 1 − skew × SR + (kurtosis − 1) × SR² / 4
   DSR = Φ((SR − hurdle) × √((T−1)/V))
   ```

   Use lower-tail symmetry for large N. The report includes
   `daily_dsr_hurdle`, `minimum_dsr`, and each candidate's
   `daily_sharpe` and `dsr`. Undefined Sharpe or nonpositive V yields
   null DSR. Require DSR ≥ 0.95, otherwise `REJECT_DSR`. This approximation
   assumes independent trials and observations. Dependence and incomplete
   historical Sharpe dispersion limit interpretation.
4. The batch returns `ELIGIBLE_ORTHOGONAL` only if all candidates pass.
   Correlation rejection takes precedence over DSR rejection for both
   per-candidate and aggregate dispositions. Eligibility confers no
   qualification, allocation, execution or holdout authority.

## Changed files and synthetic evidence

- `research/portfolio/orthogonal_gate.py` implements the CLI and library.
- `research/portfolio/test_orthogonal_gate.py` exercises both entry points.
- `docs/specs/FLEET-786.md` defines the input, decisions and evidence.

| Check | Expected result |
| --- | --- |
| CLI replay, reversed candidate order, library comparison | Deterministic JSON, no input mutation |
| Cutoff in lead or candidate, including overwide batch | Exit 2 and no report |
| Unmatched dates, invalid dates, nonfinite numbers, duplicate keys, undercount | Reject input |
| Aligned Friday-to-Monday returns | Score five actual sessions without adding weekend returns |
| Six submitted in width eight, N=200 | Score all six with N=200 |
| Seven submitted or registered width nine | Reject without partial scores |
| Ties, single-metric veto, full-only and drawdown-only failures | Recompute ranks and enforce all four comparisons |
| Exact 0.35, no drawdown, constant or single observation | Reject correlation |
| 44 gains followed by −20%, +25% | One underwater close |
| Independent peaks, reserve, total sleeve loss | Preserve capital accounting and impact sign |
| Skew, dispersion, N=1 vs N=8, extreme N, either side of 0.95 | Apply the daily DSR hurdle before rounding |

```sh
python3 -BS -m unittest research.portfolio.test_orthogonal_gate
python3 -BS -m unittest discover -s research/portfolio
```

The 13 focused tests passed in under two seconds on Python 3.12.14.
All 19 portfolio tests passed. On the invented 20-day fixture, the actual
CLI and library agreed. Raising N from 1 to 8 lowered DSR from 0.998053 to
0.931185, changing eligibility to `REJECT_DSR` with unchanged correlations.
No historical performance was evaluated.
