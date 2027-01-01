---
ticket: FLEET-927
issue: https://github.com/Zkrausman/Gelt/issues/856
base: ddf3e0ec3437227a06bd7ba32a0342f5fa66d373
scope: Tier 1 offline M4 source selection and declaration audit
tier3_locked: true
holdout_accessed: false
---

# Generate and verify the core slimming seal

Run from a stable Linux checkout root with a local Go toolchain and a
populated module cache. Use the same platform and toolchain for both runs.

```sh
out=$(mktemp -d)
python3 -IS ops/fleet/binary_slimming_seal.py --out-dir "$out"
python3 -IS ops/fleet/binary_slimming_seal.py --verify-dir "$out"
```

`ops/fleet/binary_slimming_seal.py` creates
`core-binary-slimming.seal.json` exclusively with mode 0600. With no
arguments it writes the same bytes to stdout. Verification reads the
fixed filename and is silent on success. Check the exit code of each
operation. An old file can still exist after a failed run.

## What a successful run establishes

Generation and verification each rerun the [FLEET-906](FLEET-906.md)
graph audit with [FLEET-928](FLEET-928.md) declaration checks from the
same checkout. There is no receipt-only verification mode. The audit
requires the pinned quarantine inventory in the legacy build and its
absence in the default build. Its offline Go parser checks selected
default declarations against reserved names and tagged additions,
with the pinned disabled dispatcher exception. No product code runs.

All three graphs must pass the package layer checks. The first
non-comment wiring debt row violates the zero baseline, even within the
outer three-row limit. The existing architecture island is separate
from the manifest. The repository diff guard checks for new islands.

Verification compares the complete canonical v1 envelope, including
the final newline and lowercase SHA-256 of the compact sorted-key JSON
receipt. This rejects duplicate keys, edits to the digest and correctly
rehashed evidence for a different graph. The v1 digest covers graph
metadata. It cannot prove that a previous producer ran the declaration
scan. An older matching receipt can pass only after the current checkout
passes its own scan. Record the checkout commit and successful invocation
alongside the receipt. This evidence does not establish source body
identity, linked symbol absence or binary size.

## Verification evidence

`ops/fleet/test_binary_slimming_seal.py` uses synthetic graph listings
and runs the real offline declaration parser for the relocation case.
An ordinary declaration change preserves the receipt. Moving
`CryptoDeadbandScreen` from a tagged file into an existing default
file leaves the same graph but blocks verification and publication.
Other cases cover missing scan support, stale and corrupt receipts,
file aliases, exclusive publication, layer inversions and debt counts
of one, three and four.

```sh
python3 -m unittest ops/fleet/test_binary_slimming_seal.py
python3 -m unittest ops/fleet/test_binary_slimming_audit.py
python3 scripts/diff_guard.py "$(git merge-base origin/master HEAD)" HEAD
```

All eight seal tests and twelve audit tests passed locally. Generation
and verification on the same checkout with Go 1.26.12 succeeded with
zero wiring debt rows, layer inversions and quarantined default files.
The PR records the frozen source and committed diff guard result.
