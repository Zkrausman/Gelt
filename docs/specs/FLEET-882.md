---
ticket: FLEET-882
issue: 769
base: 10da1e2a192666dc51cfbfcd40b823064014488c
tier: 1
evidence: synthetic
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
cutoff_utc: "2025-09-11T00:00:00Z"
holdout_materialized: false
---

# SLOOS quarterly vintage readiness

`research/datalake/sloos_vintage.py` checks the preregistered ETF veto
against supplied original survey counts. The operator must establish
first-publication provenance separately. Readiness counts episodes only.
There are no price inputs, trades, return estimates or qualification
decisions.

## Reproduce the synthetic example

Run from the checkout root. The first command stages six invented releases.

```sh
stage=$(mktemp -d)
python3 -B -c 'from research.datalake.test_sloos_vintage import fixture, encode
import sys
sys.stdout.buffer.write(encode(fixture()))' > "$stage/survey.json"
python3 -B -m research.datalake.sloos_vintage --input "$stage/survey.json" \
  --as-of-utc 2022-08-01T18:00:00.000001Z --base-side-bps 25
```

## Input contract

`--input` identifies a single local UTF-8 JSON file of at most 1 MiB.
The following single-row example uses the exact required keys.

```json
{
  "schema": "gelt.sloos.vintage.v1",
  "cutoff_utc": "2025-09-11T00:00:00Z",
  "holdout_materialized": false,
  "releases": [{
    "obs_date": "2021-12-31",
    "known_at_utc": "2022-02-01T18:00:00Z",
    "release_kind": "initial",
    "respondents": 20,
    "tightened": 4,
    "eased": 2,
    "stronger": 1,
    "weaker": 3
  }]
}
```

- Counts must be unsigned JSON integers of up to 18 digits. Respondents
  must be positive. Neither opposing pair may sum to more than the total.
  The remaining responses can be neutral. Duplicate keys, booleans as
  numbers, revisions and missing fields fail validation.
- Observation calendar quarters and UTC publication instants must both
  increase strictly. Publication must be on or after the observation
  date. Supply full UTC seconds ending in Z with up to six fractional
  digits. Both dates must precede the exclusive cutoff. The loader
  refuses sealed or cutoff-and-later dated paths, symlinks and parent
  traversal. The full bundle is validated before any time restriction.
- `--as-of-utc` optionally sets a pre-cutoff decision instant. Only
  publications strictly earlier than the decision enter the report.
  Without this flag all pre-cutoff releases enter. Never use observation
  quarter-end as a publication proxy.

## Calculation and output

The indices are `T = 100 × (tightened − eased) / respondents` and
`D = 100 × (stronger − weaker) / respondents`. A veto requires both
`T > 5` and `D < -5`. The validator compares exact integer products before
division. A run of vetoes counts once until a published non-veto.
Missing quarters never reset the run. The first veto release in a run
determines its UTC year. At least three runs must start before the
exclusive decision boundary, including a start in 2022.

`--base-side-bps` accepts a plain nonnegative decimal below 5000 with
up to 12 fractional digits. The fixed 2× stress doubles the base fee
of 25 bp per side to 50 bp. For stressed side rate r, the fee-inclusive
round-trip gross hurdle is 10000 × ((1 + r) / (1 − r) − 1), exactly
20000/199 bp at the default. Fees never affect episode counts.

On valid input the CLI exits 0 and emits one `gelt.sloos.readiness.v1`
JSON line. `readings` lists observation and release clocks, T, D and
`veto`. Each index and `fees.gross_breakeven_bps` carries exact
`numerator` and `denominator` strings plus a `decimal` string computed
with 50 significant digits and half-even rounding. The report includes
`as_of_exclusive_utc`, `episode_releases_utc`, `veto_episode_count`,
`has_2022_episode` and `ready_for_preregistered_screen`. The synthetic
example has three episodes and passes. At the final publication instant
it has only two and fails. Empty evidence is insufficient. Invalid
input exits 1 with `INVALID_INPUT`, false readiness and no partial
readings. Invalid CLI syntax exits 2. All evidence remains unverified.

## Verification

`research/datalake/test_sloos_vintage.py` passed 11 deterministic tests.
The related vintage CLI and Batch 21 suites passed 21 tests on synthetic
fixtures. No provider, credential, holdout, historical tape or paid call
was used.

```sh
python3 -m unittest research/datalake/test_sloos_vintage.py
python3 scripts/diff_guard.py "$(git merge-base origin/master HEAD)" HEAD
```
