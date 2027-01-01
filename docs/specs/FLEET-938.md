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

Place the six existing artifacts in one local directory. Supply lowercase SHA-256
pins over the complete M1 and M2 files, including any final newline, retained
independently when their producers verified them. Their embedded hashes describe
source evidence. Computing new pins from the files under inspection would miss
a replacement of those files.

```sh
python3 -IS ops/fleet/milestone_seals_index.py --seals-dir "$seals" \
  --m1-sha256 "$gate_pin" --m2-sha256 "$collar_pin"
```

The index always checks all six names. An absent required pin makes that
artifact invalid. Optional `--m3-sha256` through `--m6-sha256` pins add the
same whole-file check. Use them to identify specific retained runs, especially
for M3 and M4 where a changed receipt could carry a recomputed checksum.

| Milestone | Filename | Integrity checks |
| --- | --- | --- |
| M1 | `stage2-gate.json` | File pin, morning/soak/healthcheck digest fields, nested locks and options, complete unsigned owner-review pass |
| M2 | `collar-calibration.seal.json` | File pin, synthetic normalized report, quote and observation digest fields |
| M3 | `batch21-vintage.seal.json` | Sorted compact UTF-8 receipt **with LF**, index and eleven source digest fields |
| M4 | `core-binary-slimming.seal.json` | Sorted compact receipt **without LF**, three graph digest fields and zero debt and inversions |
| M5 | `tier3-fee-audit.seal.json` | Compact Go field order before appending `sha256`, without LF, checked against the [fixed fee digest](FLEET-926.md) |
| M6 | `m6-equities-tbill-carry.seal.json` | Sorted compact receipt **without LF**, checked against the full [frozen projection](FLEET-931.md) including both historical manifest identities |

M3, M4 and M6 require one final LF on the outer envelope. The M6 test
reconstructs the expected receipt from the two checked-in batch reports,
the seven checks for each dataset and the fixed synthetic carry comparison.
A healthy audit alone cannot establish the identity of either panel.

Every artifact must have the matching v1 schema and a Boolean Tier 3 lock.
All occurrences of `options_live_unlock_usd` must equal the string `"2500.00"`.
The reader rejects duplicate keys, non-UTF-8 input, links, special files,
files over 16 MiB, parent traversal and case-insensitive `sealed-holdout-`
in directory paths or decoded JSON keys and values. It opens only the fixed
names and never follows paths from a document.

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

Readiness concerns the supplied artifacts only. The index does not rerun
the upstream evidence checks, declaration scan, historical lake audit or
trading logic. Use the original verifiers for those checks. No account,
network, credentials, qualification, live allocation or activation is involved.

## Files and verification

- `ops/fleet/milestone_seals_index.py` implements the read-only stdlib CLI.
- `ops/fleet/test_milestone_seals_index.py` tests all six formats, tampering,
  missing inputs, unsafe files, policy checks, redaction and repeatability.
- `docs/specs/FLEET-938.md` records usage and evidence.

```sh
python3 -IS ops/fleet/test_milestone_seals_index.py
python3 -ISB -m unittest discover -s ops/fleet -p test_milestone_seals_index.py
python3 -m unittest ops/fleet/test_milestone_seals_index.py
python3 scripts/diff_guard.py origin/master HEAD
```

All three focused invocations passed 13 tests each. With Python 3.14,
`-IS -m unittest ops/fleet/test_milestone_seals_index.py` cannot import
`ops` because isolated mode omits the checkout from the module path.
Discovery explicitly supplies the test directory. The diff guard requires
both revisions. The existing Batch 21, binary slimming and M6 seal suites
passed 26 tests. A separate offline smoke run combined fresh synthetic M3,
checkout M4 and Go M5 output with fixture M1, M2 and reconstructed M6.
No private lake or real trading evidence was used.
