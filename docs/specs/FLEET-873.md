---
ticket: FLEET-873
issue: 754
base: 9fc35ccf95b71a15fc9395fb31986c3fc8a88e25
tier: 1
evidence: synthetic
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
cutoff_utc: "2025-09-11T00:00:00Z"
holdout_materialized: false
---

# Offline Batch 21 quarterly diagnostics

## Reproduce the fixture

With Python 3.12 or newer at the checkout root, run the following in a shell. The first block
stages invented data in a fresh directory and records the fixture digest.

```sh
stage=$(mktemp -d)
pin=$(python3 -B - "$stage" <<'PY'
from pathlib import Path
import sys
from research.datalake.test_vintage_eval_cli import fixture
from research.factory.ledger import digest, encode
raw = encode(fixture())
(Path(sys.argv[1]) / "normalized.json").write_bytes(raw)
print(digest(raw))
PY
)
```

One evaluation command writes both reports.

```sh
python3 -B -m research.datalake.vintage_eval_cli \
  --bundle "$stage/normalized.json" --sha256 "$pin" --out "$stage/reports"
```

## Input and limits

`research/datalake/vintage_eval_cli.py` takes three required flags.

- `--bundle` names a local normalized [FLEET-867](FLEET-867.md) JSON
  bundle with both opens panels, up to 8 MiB. It must cover the same
  two or more quarters in both sleeves and retain at least two opens
  per sleeve after each omission.
- `--sha256` pins those exact bytes. For a staged ingest use the trusted
  receipt's lowercase `normalized_sha256`. The digest establishes byte
  identity only. The CLI uses `vintage_ingest.checked`, then calls
  `batch21_vintage_macro_signals.evaluate` with stress enabled.
- `--out` names a new directory under an existing local parent. The CLI
  stages both files privately before renaming the directory. Invalid
  inputs or destinations exit nonzero without publishing a report pair.

Both paths reject symlinks, parent traversal, sealed-holdout markers and
dates from September 11, 2025 onward, including compact and partitioned
dates. All releases, observations and opens must precede the exclusive
UTC cutoff. The exact cutoff and Boolean false above are mandatory.
Every normalized BTC report must carry string code `133741` and size
`5` BTC. Micro `133742` or missing identity invalidates the entire bundle
before shares or quarter exclusions. CPIAUCNS uses first prints only,
strictly after the release date. A revision cannot fill a missing print.

## Output

`report.json` is deterministic UTF-8 JSON with schema
`gelt.vintage.eval.v1`, `normalized_sha256`, the Batch 21 policy and
contract fields, `evidence=SUPPLIED_UNVERIFIED`, `full` and
`leave_one_quarter_out` keyed by omitted UTC quarter (`YYYY-Qn`).
Each run has `1x`, `2x` and `3x`, with one `btc` ledger and three `etf`
ledgers per tier. Multiply 25 bp for BTC and 5, 10, 15 bp for GLD+XLE
by the tier per side. Ledgers retain exact rational strings for returns,
drawdown, final USD and fees, plus trades, trip counts, blocked opens
and rolling turnover. Omissions remove reference and publication
quarters and liquidate before the gap under FLEET-867.

`report.md` compares full and omitted runs at each cost with net return,
maximum drawdown, fees and trips. Percentages and USD round to four
decimal places with ties to even. Use JSON for exact calculations.

## Verification

`research/datalake/test_vintage_eval_cli.py` exercises synthetic
normalization, duplicate keys, pins, path and timestamp rejection,
release lag, cost coverage and byte-identical reruns. The focused suite
passed 21 tests. The separate ingest sign-reversal regression passed.
No historical evaluation, provider requests, credentials, orders,
deployment, spend or qualification.

```sh
python3 -m unittest research/datalake/test_vintage_eval_cli.py research/campaigns/test_batch21_vintage_macro_signals.py
python3 -B -m unittest research.datalake.test_vintage_ingest.Ingest.test_sign_reversal_rejected_before_normalization
python3 scripts/diff_guard.py "$(git merge-base origin/master HEAD)" HEAD
```
