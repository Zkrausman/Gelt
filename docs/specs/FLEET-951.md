---
ticket: FLEET-951
issue: https://github.com/Zkrausman/Gelt/issues/910
base: a45ec1ca06cac01909d44b8cc666f2e79dd42f34
scope: Tier 1 offline block-bootstrap stability audit
tier3_locked: true
holdout_accessed: false
---

# Bootstrap stability of a $500 account

Run `gelt-execsim bootstrap-audit returns.json` to write one JSON report to
stdout. This offline simulation measures how often a path touches $425.
It cannot place orders, change account state or qualify a strategy.
A breaker touch is a valid result. Invalid fixtures exit nonzero without a report.

## Example fixture

```json
{
  "tier3_locked": true,
  "seed": 951,
  "block_len": 2,
  "trials": 20,
  "fee_drag_bps_per_session": 0,
  "returns": [
    {"timestamp": "2025-09-04", "return": -0.25},
    {"timestamp": "2025-09-05", "return": 0.125},
    {"timestamp": "2025-09-08", "return": -0.125},
    {"timestamp": "2025-09-09", "return": 0.25},
    {"timestamp": "2025-09-10", "return": 0.5}
  ]
}
```

The example produces net return percentiles of −37.70751953125%,
−19.25048828125%, 15.3564453125%, 53.80859375% and 156.34765625%.
The P95 maximum drawdown is 37.70751953125%. Nine of twenty paths
touch the breaker, giving `breaker_touch_probability` of 0.45.

## Fixture contract

- Supply a regular single-link local `.json` file up to 4 MiB. Symlinks,
  traversal and paths containing `sealed-holdout-` are refused. The reader
  checks parent directories, including the working directory for relative paths.
- Each field is required exactly once except optional `fee_drag_bps_per_session`
  (default zero). Use JSON numbers and keep `tier3_locked` true. Unknown
  fields, nulls, duplicate keys and trailing data fail.
- Provide 1–24,000 strictly increasing UTC session dates in YYYY-MM-DD
  format before 2025-09-11. Each return is a finite simple fraction,
  so 0.01 means a 1% gain. The caller supplies the history and its dates.
  The audit does not authenticate provenance or fill missing sessions.
- Use an unsigned 64-bit seed (including zero), a block length from one
  through the series length and 1–100,000 trials. The product of trials
  and sessions may not exceed 10,000,000.
- Fee drag ranges from 0 to 10,000 basis points. Subtract it divided by
  10,000 from each return before compounding. Refuse net session losses
  beyond 100% and any overflow of simulated equity.

## Calculation

Each run initializes a local Go PCG with `(seed, 0)`. For each trial,
draw contiguous blocks with replacement. Each possible full block start
is equally likely. Blocks can overlap and never wrap. Truncate the final
block to match the original session count.

Start equity and its running peak at $500. Multiply equity by one plus the
net return each session. Record a touch once per trial if any session ends
at or below $425, including paths that recover. Continue through the last
session. Maximum drawdown is the largest percentage decline from the
running peak. Net return is the percentage change from starting equity.
Both distributions use the empirical nearest rank, rounding the desired
fraction of trials up to a one-based rank. Statistics use float64 with
no intermediate rounding to cents. Only the touch comparison allows $1e-9
of floating-point error. Touch probability is a fraction in [0, 1].

## Changed files and verification

- `internal/simulation/bootstrap_eval.go` validates and resamples the series.
  `internal/simulation/bootstrap_eval_test.go` pins the distribution above
  and covers seed and block changes, fee drag, recovery, drawdown and bounds.
- `cmd/gelt-execsim/main.go` dispatches to `cmd/gelt-execsim/bootstrap_cmd.go`.
  `cmd/gelt-execsim/bootstrap_cmd_test.go` checks byte-identical replay,
  positive and negative series, invalid JSON, paths and output failures.
- `docs/specs/FLEET-951.md` records the contract and synthetic example.

On Linux with Go 1.26.12 the focused race tests passed. The maximum-work
test (100,000 trials of 100 sessions with one-session blocks) took 0.17 s
in a local non-race run. Timing depends on the host.

With one two-session block and zero fees, +100% followed by −57.5% ends
at $425 (425.00000000000006 in float64). The regression reproduced a missed
touch before the fix. The corrected probability is 1. A −57.499% second
session ends at $425.01 and keeps the probability at 0.

```sh
go test -race ./internal/simulation ./cmd/gelt-execsim
go test -count=1 -v -run '^TestBootstrapWorkBudget$' ./internal/simulation
python3 -m unittest scripts.test_diff_guard scripts.test_diff_guard_edges
python3 scripts/diff_guard.py origin/master HEAD
```
