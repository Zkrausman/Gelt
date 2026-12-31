---
ticket: FLEET-906
issue: https://github.com/Zkrausman/Gelt/issues/813
base: 2d93e3dbce2a9e01d395097847897de90e1f7183
scope: Tier 1 offline build graph and source selection audit
tier3_locked: true
holdout_accessed: false
---

# Audit daily batch isolation

Run from the Linux checkout root with Go 1.26 and the module cache
already populated. To save a receipt in a new temporary directory, run

```sh
out=$(mktemp -d)
python3 -IS ops/fleet/binary_slimming_audit.py --out-dir "$out"
```

Omit `--out-dir` to emit the same JSON on stdout. The file form creates
`core-binary-slimming.seal.json` exclusively with mode 0600. Use a fresh
directory for every run. A failed invocation exits nonzero and cannot
certify an old file. No product commands, historical inputs, network
services, broker calls or trading authorization are involved.

## Graph comparison

Three offline `go list -deps -mod=readonly` calls cover the default build,
`legacy_batches` and the architecture suite's two optional command tags
(`gelt_btc_paper,gelt_openai_costs`). The subprocesses use the local
toolchain and disable workspace, user Go configuration, proxy, VCS and
checksum database lookups. Missing modules fail the audit.

The audit walks each command's own local import closure, counting each
package once. It counts selected Go and cgo source files, excluding tests,
the standard library and external dependencies. The legacy profile shows
the opt-in footprint before exclusion. The default profile shows the
result after exclusion. These counts do not measure linked binary size.

The initial measurement below uses `6b536dcc`. The integration base adds
unrelated Go files. The test measures both profiles again on each checkout
and checks the difference instead of freezing their absolute totals.

| Command | Local packages in each profile | Legacy files | Default files | Quarantined legacy | Quarantined default |
| --- | ---: | ---: | ---: | ---: | ---: |
| gelt-shadow-fleet | 49 | 371 | 357 | 14 | 0 |
| gelt-barbell-paper | 8 | 87 | 73 | 14 | 0 |
| gelt-lifecycle | 30 | 205 | 191 | 14 | 0 |
| gelt-execsim | 8 | 89 | 75 | 14 | 0 |
| gelt-qualify (control) | 24 | 180 | 149 | 32 | 0 |

The pinned [FLEET-892](FLEET-892.md) inventory contains 14 barbell
implementations. The [FLEET-877](FLEET-877.md) control adds 17 qualification
implementations and the enabled dispatcher. These 18 files replace one
disabled dispatcher, so the control's net reduction is 31. A lost tag
must fail even if it shrinks the observed difference between builds.
Production commands must never reach the qualification command.

The layer map comes from `test/archcheck/graph_test.go`. Unknown packages,
upward edges in any profile, and any non-comment row in
`testdata/wiring_debt.txt` fail the audit. There were zero inversions and
zero debt rows. The nine architecture roots reached 51 of 52 libraries.
The existing island `gelt/pkg/server/auth` is reported separately.
The existing architecture tests and diff guard continue to enforce the
island ratchet. The audit adds no exemption.

## Receipt and verification

The envelope contains `receipt` and its lowercase SHA-256 over compact
sorted-key JSON without the final newline. Schema
`gelt.core-binary-slimming.v1` fixes the lock, zero guard counts, package
inventories, command metrics and architecture summary. Each graph digest
covers sorted local package names, command identities, selected filenames
and local imports. Changes to source bodies alone do not change this
receipt. Compare receipts on the same platform with the same Go toolchain.
No absolute paths or timings enter the digest.

- `ops/fleet/binary_slimming_audit.py` builds, validates and emits the seal.
- `ops/fleet/test_binary_slimming_audit.py` mutates synthetic graphs and
  checks policy, schema, offline execution settings and publication.
- `test/archcheck/slimming_audit_test.go` invokes the actual CLI, checks the
  digest, compares the architecture graph and independently checks file
  selection with `go/build`.
- `docs/specs/FLEET-906.md` records the measurements and verification.

The initial local CLI took 0.776 seconds with cached dependencies.
`python3 -B -m unittest ops/fleet/test_binary_slimming_audit.py` passed
eight tests in 0.091 seconds on the integration base.
Run `go test -race -p 2 -v -run '^TestSlimmingAudit$' ./test/archcheck`
for current counts and
`python3 scripts/diff_guard.py "$(git merge-base origin/master HEAD)" HEAD`
for the committed patch. The PR records the final results.
