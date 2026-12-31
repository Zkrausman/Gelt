---
ticket: FLEET-920
issue: https://github.com/Zkrausman/Gelt/issues/839
base: aaf9c9d9e3b514b7f56b2dd41ebb6c92a288c580
scope: Tier 1 offline M6 ETF lake hygiene and pre-cutoff validation
tier3_locked: true
holdout_materialized: false
---

# Audit M6 training and validation data

Run `python3 ops/fleet/m6_datalake_audit.py --lake-dir <path>`.
The audit checks only two child names. It never enumerates the lake root
or opens unrelated siblings. One or both datasets must exist, and every
present dataset must pass.

| Child directory | Required manifest schema | Symbols |
| --- | --- | ---: |
| `trainval-tbill-etf-2-1d` | `gelt.tbill-etf-train-val.v1` | 2 |
| `trainval-gics11-etf-16-1d` | `gelt.gics11-etf-train-val.v1` | 16 |

Reject `SEALED-HOLDOUT-` in the supplied or absolute path, ignoring case,
before filesystem traversal. Reject parent traversal and symlinks at every
level. A symlink's text can identify a sealed path without following it.
Open children relative to pinned directory descriptors. Require current
effective user ownership, exact 0700 on the lake and dataset directories,
and exact 0600 on regular, single-link files of 1 byte through 1 MiB.
Recheck file identity and change time after validating each dataset.

Use the [FLEET-912](FLEET-912.md) format and validators. Hash the canonical
nested manifest in `manifest.json` with SHA-256. Require exactly that
envelope and the pinned `<sha256>.json` payloads inside each dataset.
Check each raw payload digest and canonical encoding. Canonical JSON uses
sorted keys and compact separators. Reject duplicate keys, nonfinite
values and floating-point tokens.

Require literal false `holdout_materialized`, exclusive `end` 1757548800
(2025-09-11 UTC), and exactly 1,288 increasing UTC midnight sessions
strictly before that instant. Each symbol must match every session in
order, the expected symbol identity and the complete manifest provenance.
Feed must be iex or sip and may differ between datasets. A matching hash
alone cannot establish alignment, source authenticity or exchange coverage.

## Results

Exit 0 only when healthy. Exit 1 on refusal. Emit one sorted JSON object
with `tier3_locked: true`, `healthy` and `datasets`. Each recognized dataset
reports `healthy`, a list of completed `checks` and an `error` on refusal.
Lake and argument errors appear at the top level. The first failure in
each dataset stops its checks while the other dataset remains independent.
Reports contain only fixed names, codes and booleans.

| Failure | Possible codes |
| --- | --- |
| Invocation or discovery | `INVALID_ARGUMENTS`, `PATH_REFUSED`, `HOLDOUT_PATH_REFUSED`, `NO_M6_DATASET` |
| File safety or access | `SYMLINK_REFUSED`, `PERMISSIONS_REFUSED`, `FILE_REFUSED`, `INPUT_CHANGED`, `UNREADABLE_LAKE`, `UNREADABLE_DATASET` |
| JSON or integrity | `INVALID_JSON`, `INVALID_JSON_OBJECT`, `MANIFEST_DIGEST_MISMATCH`, `BAR_DIGEST_MISMATCH`, `NONCANONICAL_BARS` |
| Dataset contract | `WRONG_UNIVERSE`, `INVALID_MANIFEST`, `CUTOFF_REFUSED`, `INVENTORY_MISMATCH`, `FEED_REFUSED`, `INVALID_SERIES` |

## Scope and evidence

- `ops/fleet/m6_datalake_audit.py` implements the read-only CLI.
- `ops/fleet/test_m6_datalake_audit.py` creates only temporary synthetic
  fixtures, including rehashed misaligned bars and a mixed-health pair.
- `docs/specs/FLEET-920.md` records the checks and failure contract.

`python3 -B -m unittest -v ops.fleet.test_m6_datalake_audit` passed nine
tests in 0.737 seconds. No actual lake, sealed data, retrieval, qualification,
timers, trading, network calls or spend are involved in the audit or tests.
