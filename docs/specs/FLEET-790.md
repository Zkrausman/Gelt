---
ticket: FLEET-790
issue: https://github.com/Zkrausman/Gelt/issues/592
base: 828fe57daef97bbb9a66a90758d90928b0c3f8e9
scope: Offline Python bench screening with synthetic pre-cutoff returns
status: NOT_QUALIFIED
tier3_locked: true
holdout_accessed: false
---

# Portfolio bench screen

Run from the repository root using Python 3.12 or later.

```sh
python3 -IBS research/portfolio/run.py --bench < frozen-batch.json
```

The bench command reads one UTF-8 JSON object from stdin and writes one
sorted JSON line. The Python API is `research.portfolio.run.evaluate_bench(packet)`.
The separate two-path [FLEET-528](FLEET-528.md) command reproduces a historical
leaderboard. It has no registered bench roster or cumulative trial count.
The bench command never opens that cache, runs Go or requests market data.

## Input

Use the [FLEET-786](FLEET-786.md) packet with optional `n_trades`.
This intentionally short example demonstrates missing statistical evidence.

```json
{
  "trials": 17,
  "batch_width": 2,
  "n_trades": {"a": 1, "b": 0},
  "lead": [
    {"timestamp": "2024-01-05", "return": -0.04},
    {"timestamp": "2024-01-08", "return": 0.02}
  ],
  "candidates": {
    "a": [
      {"timestamp": "2024-01-05", "return": 0.01},
      {"timestamp": "2024-01-08", "return": -0.01}
    ],
    "b": [
      {"timestamp": "2024-01-05", "return": 0},
      {"timestamp": "2024-01-08", "return": 0}
    ]
  }
}
```

- Supply 1–24,000 aligned UTC sessions per series before 2025-09-11.
  Use YYYY-MM-DD or midnight UTC with the T00:00:00Z suffix. Dates must
  strictly increase. Shared nontrading days may be absent. No gap filling,
  intersection or clipping occurs. Daily simple net returns are finite
  numbers from −1 through 10¹² with at most 24 fractional decimal places.
- Include all registered attempts to date in integer `trials` (cumulative N).
  The optional integer `batch_width` covers the current proposals only and
  defaults to the submitted count. Require 1 ≤ submitted ≤ width ≤ N < 2⁶³.
  Candidate IDs use 1–128 ASCII letters, digits, periods, underscores or
  hyphens. If supplied, `n_trades` must map those same IDs to nonnegative
  integer executed trade counts. The caller attests roster, counts, dates
  and costs. A nonzero return does not establish a trade.
- Malformed input, missing or mismatched timestamps, duplicate keys,
  nonfinite values or invalid counts cause exit 2 and empty stdout.
  The library raises ValueError on invalid packets. Valid research
  rejections exit 0 with explicit reasons.

## Reading the result

Schema `gelt.research.portfolio.bench.v1` echoes the inclusive dates,
session count, cumulative trials, batch width, daily DSR hurdle and family
metadata. Each entry in `candidates` has `orthogonal_verdict` equal to
`PASS` only when `reject_reasons` is empty. Any veto produces `REJECT`.

| Evidence | Rule and rejection code |
| --- | --- |
| `crisis_dd_corr`, `crisis_dd_spearman` | Signed Pearson and tied-rank Spearman on days when the lead closes below its running peak. Both must be defined and strictly below 0.35. Otherwise `CRISIS_DD_CORR`. |
| `full_corr` | Same two strict tests over all sessions. Otherwise `FULL_CORR`. |
| `cumulative_trials_dsr` | Require a defined daily DSR ≥ 0.95. Otherwise `CUMULATIVE_TRIALS_DSR`. |
| `pbo_cscv` | Require eight-block CSCV PBO < 0.50. Otherwise `PBO_CSCV`. |
| `spa_pvalue` | Require the one-sided family SPA p-value against cash ≤ 0.05. Otherwise `SPA_PVALUE`. |

The orthogonality gate uses exact scaled Decimal inputs and integer
comparisons before reporting correlations. Cumulative N sets the expected
maximum Sharpe quantiles. Dispersion uses the submitted Sharpes with the
sampling-error floor. DSR approximates independent trials and observations.
Dependence and missing historical Sharpe dispersion limit interpretation.

The PBO and SPA cutoffs follow [FLEET-639](FLEET-639.md) and
`research/factory/screener.py:gates`. This screen uses those two family
tests only. Their shared results appear on every candidate. They cannot
establish individual significance. The statistics APIs consume floats in
one aligned day-by-candidate matrix sorted by ID, including candidates that
failed a different gate. SPA uses seed 552, mean block length 10 and 2,000
joint stationary bootstrap draws.

Missing evidence stays null and vetoes a pass. Both family tests require
at least 160 sessions. PBO also needs two or more candidates. SPA requires
at least 15 trades per candidate. Reasons use `PBO_CSCV_` or `SPA_` plus
`INSUFFICIENT_SAMPLES` or `ZERO_VARIANCE` from the respective API. Missing
trade counts suppress SPA. A registered width above the submitted count
suppresses both family tests with `INCOMPLETE_FAMILY`. More than six
submissions or width above eight yields `REJECT_BATCH_TOO_WIDE` on every
candidate with null metrics. A pass grants no qualification or trading
authority.

## Changed files and synthetic evidence

- `research/portfolio/run.py` dispatches the CLI and evaluates all three APIs.
- `research/portfolio/test_run.py` covers the CLI, scoring and failure cases.
- `docs/specs/FLEET-790.md` records the contract and evidence.

All 27 portfolio tests passed on Python 3.12.14. The 61 data-lake, 24
statistics and 31 diff-guard tests passed locally. Five synthetic CLI runs
on 160 sessions each produced zero network syscalls under Linux strace.
The clean case repeated byte for byte. Rounded results for candidate a follow.

| Fixture | Crisis Pearson | DSR | PBO | SPA | Verdict |
| --- | ---: | ---: | ---: | ---: | --- |
| Clean, N=2 | 0.0690 | 0.9987 | 0 | 0.0005 | PASS |
| Crisis only | 0.8783 | 1.0000 | 0 | 0.0005 | REJECT |
| Same clean returns, N=100,000 | 0.0690 | 0.2033 | 0 | 0.0005 | REJECT |
| Training winner reverses in all 70 splits | 0.0690 | 0.9987 | 1 | 0.0005 | REJECT |
| Negative means | 0.0690 | 0.1675 | 0 | 1 | REJECT |

Missing and shifted dates exited 2 with no partial report. No historical
or sealed data was read to produce these results.
