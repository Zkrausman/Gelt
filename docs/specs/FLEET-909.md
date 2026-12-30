---
ticket: FLEET-909
issue: 816
base: 24c269fbeabc5e23b3a9170d577662297c84c459
tier: 1
evidence: SYNTHETIC
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
cutoff_utc: "2025-09-11T00:00:00Z"
holdout_materialized: false
---

# Weekly DOL claims vintage validator

This offline check evaluates invented initial and continuing claims counts.
It makes no historical, performance or eligibility claim. It reads no
files, fetches no releases, and uses no prices, accounts or credentials.

## Input contract

Call `research.datalake.dol_claims_vintage.evaluate(bundle, as_of_utc=...)`
with a dictionary or `evaluate_json(raw, as_of_utc=...)` with UTF-8 bytes.
The JSON entry point rejects duplicate keys, floats and nonfinite numbers.
The following synthetic one-release example shows all required fields.
Extra fields at any level are invalid.

```json
{
  "schema": "gelt.dol.claims.vintage.v1",
  "evidence": "SYNTHETIC",
  "cutoff_utc": "2025-09-11T00:00:00Z",
  "holdout_materialized": false,
  "releases": [{
    "published_utc": "2024-11-27T13:30:00Z",
    "initial": {
      "week_ending": "2024-11-23",
      "release_kind": "first_print",
      "vintage_utc": "2024-11-27T13:30:00Z",
      "claims": 100
    },
    "continuing": {
      "week_ending": "2024-11-16",
      "release_kind": "first_print",
      "vintage_utc": "2024-11-27T13:30:00Z",
      "claims": 800
    }
  }]
}
```

- Supply a nonempty, contiguous sequence. Each initial observation ends
  on Saturday and the continuing observation ends exactly one week earlier.
  Both advance seven days per row. Publication must follow the initial
  Saturday and precede the next Saturday. This permits holiday shifts.
  Gaps, reissues, duplicates and reordered rows invalidate the bundle.
- Each series declares its own first print at the common publication
  instant. A later vintage cannot replace an earlier count. The validator
  checks these declarations and cannot authenticate mislabeled values.
  Counts must be nonnegative integers with at most 18 digits.
- Use ISO dates and explicit UTC timestamps with seconds, a final `Z`
  and optionally one to six fractional digits. All observation dates,
  publication and vintage times and any supplied decision time must
  precede 2025-09-11 UTC. The cutoff field is a fixed policy marker.
- The complete bundle must pass before any result is returned. Only rows
  published strictly before the optional decision instant enter the
  calculation. Omitting it uses the exclusive cutoff.

## Fixed rule

Both comparisons are unavailable for the first 12 releases. Starting
with release 13, compare `13 * sum(last 4) > 4 * sum(last 13)` separately
for each series, including the current print. Equality is false. A veto
requires both comparisons to be true on this release and the previous
one. Release 14 is the earliest possible confirmation. Either series
failing clears confirmation. Each transition into veto starts one episode
dated at the confirming publication. The 2022 flag uses this date.

## Synthetic evidence and changed files

- `research/datalake/dol_claims_vintage.py` validates and evaluates the stream.
- `research/datalake/test_dol_claims_vintage.py` supplies all fixtures.
  Three isolated paired spikes in 76 releases produce nine veto readings
  across three runs beginning 2021-12-09, 2022-06-09 and 2023-01-12.
  Separate regressions reject an April 7 vintage substituted for a
  March 31, 2022 print and accept a November 21 to November 27, 2024
  Thursday-to-Wednesday publication pair. All counts are invented.
- `docs/specs/FLEET-909.md` records the contract and reproduction commands.

All 10 focused tests passed. A separate check against exact fractional
means matched 12,000 synthetic readings across 100 streams (seed 909).

```sh
python3 -m unittest research/datalake/test_dol_claims_vintage.py
python3 scripts/diff_guard.py "$(git merge-base origin/master HEAD)" HEAD
```
