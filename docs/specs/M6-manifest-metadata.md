---
ticket: M6-manifest-metadata
base: 6b536dcc06cc9f6681d67216d3d2566bbd1eb956
scope: Accept and strictly validate six canonical datalake manifest metadata keys in the M6 ETF validator
tier3_locked: true
holdout_materialized: false
---

# M6 ETF manifest metadata validation

Extends `research/datalake/gics_etf_universe.py:_header` to accept and strictly
validate the six optional canonical datalake metadata keys already emitted by
the Train+Val manifest format alongside `venue`, `start`, and `trainval_sessions`:

| Field | Validation |
| --- | --- |
| `calendar_sha256` | Lowercase 64-char hex SHA-256 string (`PIN`) |
| `start_utc` | Exact UTC ISO-8601 string matching `sessions[0]` |
| `end_exclusive_utc` | Exact UTC ISO-8601 string matching `CUTOFF` (`2025-09-11T00:00:00Z`) |
| `validation` | Day-aligned UTC integer strictly between `sessions[0]` and `CUTOFF` |
| `validation_utc` | Requires `validation` present; exact UTC ISO-8601 string matching `validation` |
| `holdout_end` | Day-aligned UTC integer strictly greater than `CUTOFF` (`holdout_materialized` remains strictly `false`) |

Unknown keys, mismatched UTC timestamps, non-day-aligned epochs, out-of-range
`validation` or `holdout_end` values, and malformed `calendar_sha256` digests
still fail closed with `INVALID_DATASET` / `INVALID_MANIFEST`.

## Changed files

- `research/datalake/gics_etf_universe.py`
- `research/datalake/test_gics_etf_universe.py`
- `ops/fleet/test_m6_datalake_audit.py`
- `docs/specs/M6-manifest-metadata.md`

## Evidence

- `python3 -m unittest research/datalake/test_gics_etf_universe.py ops/fleet/test_m6_datalake_audit.py` — `21/21` passed (`2.26s`).
- `python3 -IS ops/fleet/m6_datalake_audit.py --lake-dir <local-lake>` — exited `0` (`healthy: true`, `7/7` checks on both `trainval-tbill-etf-2-1d` and `trainval-gics11-etf-16-1d`).
- `python3 scripts/diff_guard.py "$(git merge-base origin/master HEAD)" HEAD` — `wiring-islands base=1 head=1 new=0`.
