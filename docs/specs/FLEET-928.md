---
ticket: FLEET-928
issue: https://github.com/Zkrausman/Gelt/issues/863
base: fb71298dae8c9cff21c5ddc62e53abe15c1f688c
scope: Tier 1 offline Go source declaration quarantine
tier3_locked: true
holdout_accessed: false
---

# Refuse legacy declarations in the default source graph

[The graph audit](FLEET-906.md) checks 14 barbell and 18 qualification
filenames. Moving a function into an existing default file can preserve
both filename sets. It can also remove the name from the tagged file,
so intersecting only the two current declaration sets misses a true move.

## Scope and files

- `ops/fleet/binary_slimming_audit.py` retains the filename, dispatcher,
  layer and reachability checks. It parses every local default Go and cgo
  source selected by `go list` and the verified `legacy_batches` additions.
  A temporary Go standard-library helper receives paths as JSON. It runs
  offline with modules disabled and never compiles or runs product code.
- The audit reserves 182 barbell and 60 qualification names, plus names
  found in the tagged additions. A match in any default package, including
  an island, exits nonzero with `SYMBOL_LEAK_REFUSED` before publication.
  Package functions, types, aliases, variables and constants count.
  Method identity includes the receiver base type, independent of pointer
  syntax and type parameters. Fields, locals, comments and strings do not count.
- Only the exact SHA-256-pinned refusal stub can share `dispatchLegacy` and
  `legacyBatchTags`. Review even formatting edits to that file before
  updating its pin. Review tagged inventory changes against the independent
  name list and retain protection for rejected names on relocation.
- `ops/fleet/test_binary_slimming_audit.py` compares the pinned list with
  the actual tagged ASTs and exercises parser failures, cross-package leaks,
  dispatcher replacement and refusal without a receipt.
- `test/archcheck/slimming_audit_test.go` runs the CLI on a clean synthetic
  module, then moves `CryptoDeadbandScreen` while retaining the tagged
  filename. A separate case copies a second name from a grouped declaration
  into an existing default package. Both must leave the output directory empty.
- `docs/specs/FLEET-928.md` records the scope and verification procedure.

The v1 receipt still hashes graph metadata. The check covers declared
source names, with no claim about linked symbols, executable size or
semantically equivalent code under different names. No new dependencies,
production changes, historical inputs, credentials or broker calls are required.

## Verification

Run from the checkout root with the local Go toolchain and module cache.
The PR records the frozen commit, tree, check exits and independent review.

```sh
python3 -m unittest ops/fleet/test_binary_slimming_audit.py
go test -race -p 2 ./test/archcheck/...
python3 scripts/diff_guard.py "$(git merge-base origin/master HEAD)" HEAD
```
