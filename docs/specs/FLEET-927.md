---
ticket: FLEET-927
issue: https://github.com/Zkrausman/Gelt/issues/856
base: fb71298dae8c9cff21c5ddc62e53abe15c1f688c
scope: Tier 1 offline M4 source selection evidence
tier3_locked: true
holdout_accessed: false
---

# Generate and verify the core slimming seal

Run from the Linux checkout root with the local Go toolchain and a populated
module cache. Use the same platform and toolchain for both operations.

```sh
out=$(mktemp -d)
python3 -IS ops/fleet/binary_slimming_seal.py --out-dir "$out"
python3 -IS ops/fleet/binary_slimming_seal.py --verify-dir "$out"
```

`ops/fleet/binary_slimming_seal.py` reuses the [FLEET-906](FLEET-906.md)
offline audit. Generation writes `core-binary-slimming.seal.json` once
with mode 0600, or emits the same bytes on stdout when given no arguments.
Verification is read-only and silent on success. Check the exit code.
A failure leaves any previous evidence in place.

Both operations require the pinned quarantine inventory in the
`legacy_batches` profile and zero quarantined files in the default
profile. All three graphs, including the architecture profile, must
pass the package layer checks. The wiring debt manifest has a ceiling
of three rows and a current baseline of zero. The first non-comment row
is a regression. The existing architecture island is reported separately
and the repository diff guard still checks for new islands.

Verification recomputes the entire `gelt.core-binary-slimming.v1`
envelope from this checkout. Its lowercase SHA-256 covers the compact,
sorted-key JSON receipt. The complete file must match byte for byte,
including the final newline. This rejects duplicate keys, edits to the
digest and even correctly rehashed evidence for a different graph.
The digest provides no signer identity. The graph records selected
filenames and imports. It cannot detect source body changes, prove
symbol absence in linked binaries or measure binary size.

## Verification evidence

All six tests in `ops/fleet/test_binary_slimming_seal.py` passed locally
with synthetic graph listings, layer policy and wiring manifest. They
exercise v1 round trips, exclusive publication, file aliases, corrupt
and stale seals, missing evidence, both quarantines, inversions in each
profile and debt counts of one, three and four. No Go process runs in
these fixtures. This spec is the third changed file. The PR records the
committed diff guard result.

```sh
python3 -m unittest ops/fleet/test_binary_slimming_seal.py
python3 scripts/diff_guard.py "$(git merge-base origin/master HEAD)" HEAD
```
