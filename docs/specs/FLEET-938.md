---
ticket: FLEET-938
issue: 886
scope: Tier 1 offline milestone seal index
tier3_locked: true
options_live_unlock_usd: "2500.00"
activation: false
holdout_accessed: false
---

# Offline milestone readiness index

Place the six existing artifacts in one local directory. For **each of M1–M6**,
supply the lowercase SHA-256 of the complete file, including any final newline,
retained independently when its producer verified it. Keep those pins separate
from the inspection directory. Computing pins from the files during inspection
would miss a replacement with a recomputed checksum.

```sh
python3 -IS ops/fleet/milestone_seals_index.py --seals-dir "$seals" \
  --m1-sha256 "$gate_pin" --m2-sha256 "$collar_pin" \
  --m3-sha256 "$vintage_pin" --m4-sha256 "$slimming_pin" \
  --m5-sha256 "$fee_pin" --m6-sha256 "$carry_pin"
```

The index always checks all six names. A missing, malformed or mismatched
pin makes a present file invalid. A missing file stays missing. The index
checks the following producer rules after the file digest matches.

| Milestone | Filename | Integrity checks |
| --- | --- | --- |
| M1 | `stage2-gate.json` | Canonical unsigned owner-review pass with every gate, policy lock, option and source digest |
| M2 | `collar-calibration.seal.json` | Exact Go field order, normalized synthetic quotes, observation and quote digests, fill counts, conserved notionals and independently rounded rates |
| M3 | `batch21-vintage.seal.json` | Sorted compact UTF-8 receipt **with LF**, policy, evidence labels, index and eleven source digests, release counts and causal UTC clocks |
| M4 | `core-binary-slimming.seal.json` | Sorted compact receipt **without LF** and the producer's `binary_slimming_audit.validate` checks for inventory, architecture, profiles, counts, debt and inversions |
| M5 | `tier3-fee-audit.seal.json` | Compact Go field order before appending `sha256`, without LF, checked against the [fixed fee digest](FLEET-926.md) |
| M6 | `m6-equities-tbill-carry.seal.json` | Sorted compact receipt **without LF**, checked against the full [frozen projection](FLEET-931.md) including both historical manifest identities |

M1, M3, M4 and M6 require one final LF on the file. M2 and M5 allow
the optional final LF used by the Go CLIs. The M6 test
reconstructs the expected receipt from the two checked-in batch reports,
the seven checks for each dataset and the fixed synthetic carry comparison.
A healthy audit alone cannot establish the identity of either panel.

Every artifact must have the matching v1 schema and a Boolean Tier 3 lock.
All occurrences of `options_live_unlock_usd` must equal the string `"2500.00"`.
The reader rejects duplicate keys, non-UTF-8 input, links, special files,
files over 16 MiB, parent traversal and case-insensitive `sealed-holdout-`
in decoded JSON keys and values. Use a clean staging path accepted by
Stage 2, the collar reader and Batch 21. Hidden or reserved directories,
paths containing `holdout` or `gelt-datalake`, dates at or beyond the cutoff,
colons and backslashes are refused before any artifact read. The index opens
only the fixed names and never follows paths from a document.

## Results and limits

One sorted compact JSON line contains Boolean `ready`, ordered `missing` and
`invalid` milestone lists, and `artifacts` keyed by M1 through M6. Each row
contains the fixed filename, status and SHA-256 of the bytes read, or null
when no file was safely read. Paths, payloads, exceptions and supplied pins
stay out of the report.

| Exit | Meaning |
| --- | --- |
| 0 | All six ready |
| 1 | Missing files only |
| 2 | Invalid CLI arguments, no report |
| 3 | Any invalid artifact or unsafe or unavailable directory, including mixed failures |

Readiness concerns the supplied artifacts only. The caller is responsible
for the provenance of all six pins. The index can verify internal arithmetic
and clock consistency. Only the original verifiers can match the source
observations, release ledgers, declarations or lake to those reports. No
account, network, credentials, qualification, live allocation or activation
is involved.

## Files and verification

- `ops/fleet/milestone_seals_index.py` implements the read-only stdlib CLI.
- `ops/fleet/test_milestone_seals_index.py` tests all six formats, tampering,
  missing inputs, unsafe files, policy checks, redaction and repeatability.
- `docs/specs/FLEET-938.md` records usage and evidence.

```sh
python3 -ISB -m unittest discover -s ops/fleet -p test_milestone_seals_index.py
python3 scripts/diff_guard.py "$(git merge-base origin/master HEAD)" HEAD
```

The recovered draft accepted a rehashed M4 default command with one
quarantined file. The regression starts with the producer's validated
synthetic graph, changes that count to one and matches both checksums.
The producer and index both refuse it. Tests also exercise each missing
or wrong pin, alternate valid producer encodings, changed locks, fill
arithmetic, release clocks, rehashed fees and changed M6 manifest identity.
The path regression stages the same synthetic files below refused directory
names, checks that every digest remains null and restores a passing control.
The suite uses synthetic and checked-in public inputs.

With Python 3.14,
`-IS -m unittest ops/fleet/test_milestone_seals_index.py` cannot import
`ops` because isolated mode omits the checkout from the module path.
Discovery explicitly supplies the test directory. The diff guard requires
both revisions. The PR records the exact revisions and hosted checks.
