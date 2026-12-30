---
ticket: FLEET-908
issue: 815
base: ffcdd3b3baa7f4c5b0ae56e9b82870e1810fc2d4
tier: 1
evidence: SYNTHETIC_ONLY
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
activation: false
holdout_materialized: false
holdout_accessed: false
cutoff_utc: "2025-09-11T00:00:00Z"
---

# Batch 21 walk-forward falsification

This CLI tests two fixed rules on invented releases and opens. The receipt can
reject a weak candidate or report missing proof. It cannot qualify a strategy,
establish a historical trial count or grant access to data or execution.

## Reproduce the synthetic seal

Run at the checkout root with Python 3.12 or newer.

```sh
stage=$(mktemp -d)
pin=$(python3 -B - "$stage" <<'PY'
from pathlib import Path
import sys
from research.datalake.test_vintage_walkforward_dsr import fixture
from research.factory.ledger import digest, encode
raw = encode(fixture())
(Path(sys.argv[1]) / "synthetic.json").write_bytes(raw)
print(digest(raw))
PY
)
python3 -ISB research/datalake/vintage_walkforward_dsr.py \
  --bundle "$stage/synthetic.json" --sha256 "$pin" --out "$stage/run"
python3 -ISB - "$stage/run/batch21-vintage.seal.json" <<'PY'
import json, sys
from pathlib import Path
report = json.loads(Path(sys.argv[1]).read_bytes())
print(report["disposition"], report["reasons"])
for tier, books in report["stress"].items():
    print(tier, [(name, book["dsr"], book["flags"]) for name, book in books.items()])
PY
```

## Input and publication clocks

Supply one pinned UTF-8 JSON object with exactly three keys. Use
`schema="gelt.batch21.synthetic.v1"`, `batch21` containing the normalized
[FLEET-867](FLEET-867.md) object with both opens panels, and `sloos`
containing the [FLEET-882](FLEET-882.md) survey object. Both nested objects
require `holdout_materialized=false` and the exact cutoff above. Validate every
row before selecting any window, including unneeded observations and revisions.
Every bar, report date, observation, vintage and publication must precede the
cutoff. Only synthetic fixtures are authorized. A digest proves byte identity
alone and cannot prove origin or completeness.

- Supply 1–156 whole Monday-to-Monday weeks. Include every UTC midnight BTC
  open and every weekday GLD and XLE open (13:30 or 14:30 UTC), including
  the final Monday. This toy calendar deliberately has no holidays. Values
  are positive decimal strings. No imputation or indicator search occurs.
- Require each normalized initial leveraged-money BTC report to identify
  standard CME `133741` and size `"5"`. Reject a mixed file before computing
  shares. Use the last two actual publications strictly before the open.
  The [Batch 21](FLEET-713.md) weekly pair, delay and freshness checks apply.
  A positive change in (long − short) / open interest permits exposure on
  alternate Fridays phased from 2023-03-10. Missing evidence forces cash.
- Use original CPIAUCNS prints only after their release day. Compare the
  latest YoY with YoY three months earlier using all four first prints.
  Require at least 4% and a strict increase. Revisions cannot repair gaps.
- At each ETF open use the most recent SLOOS release strictly earlier than
  the decision. Treat publication age over 120 days or observation age over
  180 calendar days as missing. Veto when net tightening exceeds 5% and net
  demand is below −5%. Missing CPI or survey evidence forces cash.
  Count veto runs across the entire survey prefix strictly before the final
  ETF decision, even before open coverage. Only a published non-veto resets
  a run. Require three starts including one in 2022 for inference. This
  retrospective coverage check never controls earlier trades.

The CLI reads a single-link regular file up to 8 MiB. Both paths reject
symlinks, parent traversal, holdout markers and cutoff-dated paths. Duplicate
keys, JSON floating-point numbers, malformed packets, pin mismatches or an
existing destination fail with a nonzero exit and no new seal. On success
a private staging directory is renamed to the new `--out` directory.
The CLI disables sockets and never discovers market files or credentials.

## Walk-forward accounting

Warm up on 13 weeks, then advance by 13 weeks with a growing training prefix.
Keep a final shorter test fold. For each sleeve count usable scheduled
decisions strictly before each fold. If none exist, stay in cash for that fold.
These fixed rules have no fitted parameters. No training P&L enters the test
path. Test intervals are disjoint and decisions at a shared Monday belong
to the next fold. A panel with no forward interval yields no scores.

Start each independent sleeve flat with $225. Reuse the Batch 21 simulator
continuously across folds, including its entry floors, fee-inclusive budgets,
rolling turnover limits and terminal liquidation. Multiply fixed per-side fees
of 25 bp for BTC and 10 bp for the equal-dollar GLD/XLE pair by 1, 2 and 3.
The ETF fee is the middle Batch 21 assumption. No fee tier is selected.
Reprice holdings before each Monday trade and after the final liquidation.
For marks A and B the simple net return is B/A − 1. Weekly returns compound
to the fold and sleeve results. Prices, fees, returns and drawdown use exact
fractions. The receipt retains the weekly paths, fold dates, training counts,
target and missing counts, fees, maximum drawdown, trips and blocked opens.
This is a sleeve diagnostic with no account-level breaker simulation.

## Deflation and rejection

For each fee tier separately, compare the two observed weekly return paths
(N = 2). These are the only enumerated synthetic trials. Repricing the same
rules at different fees adds no trials. Require both initial training counts,
complete forward signals, sufficient survey runs, at least 52 forward weeks,
at least 13 nonzero weeks per path and two distinct, nonconstant paths.
Otherwise DSR is null. Never substitute one trial, a missing Sharpe or a
default cumulative count. These minimums are conservative fixture checks.

Use the [FLEET-786](FLEET-786.md) convention with weekly observations.
For T returns compute the mean and population central moments m₂, m₃ and m₄
as exact fractions. SR uses sample standard deviation and zero risk-free
return. Skew is m₃/m₂^(3/2) and kurtosis is m₄/m₂² without subtracting three.
The normal functions and square roots use standard Python floating-point
precision. No rounded display value enters a decision.

```text
sigma = max(sample standard deviation of both SRs, 1/sqrt(T−1))
h = −sigma × [(1−gamma) Phi⁻¹(1/N) + gamma Phi⁻¹(1/(eN))]
V = 1 − skew × SR + (kurtosis−1) × SR²/4
DSR = Phi((SR−h) × sqrt((T−1)/V))
```

Here gamma is Euler's constant and Phi is the standard normal CDF.
Nonpositive V gives null DSR. Serial dependence, correlated sleeves and the
small local trial universe limit interpretation. Missing or sub-0.95 DSR,
nonpositive net or any nonpositive fold flags `REJECT_WEAK_OR_OVERFIT`.
Otherwise the result stays `REJECT_UNPROVEN`. No verified historical registry
is available. `cumulative_trials` and `cumulative_dsr` stay null and
`qualified` stays false. Exit 0 means a receipt was produced.

## Evidence and scope

The 65-week example produced four forward folds and 52 weekly observations.
BTC's synthetic DSR was 0.991101, 0.928978 and 0.737385 at 1×, 2× and 3×.
The two higher costs triggered `LOW_DSR`. These numbers test the calculation
only. No historical performance, broker access, network fetch or spend.

- `python3 -m unittest research/datalake/test_vintage_walkforward_dsr.py`
  passed 13 tests including byte-identical CLI reruns, a two-trial reference,
  future perturbations, fee reconciliation and cutoff refusals.
- The Batch 21 signal, SLOOS and orthogonal gate suites passed 40 related tests.
  The PR records the committed diff guard, review and hosted CI results.
- Only `research/datalake/vintage_walkforward_dsr.py`,
  `research/datalake/test_vintage_walkforward_dsr.py` and
  `docs/specs/FLEET-908.md` change.
