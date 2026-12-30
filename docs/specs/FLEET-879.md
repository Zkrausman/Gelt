---
ticket: FLEET-879
issue: 764
base: de48c29c61529848103dbdd9fc4e93d7b6047425
tier: 1
evidence: synthetic
tier3_locked: true
signoff: UNSIGNED
activation: false
---

# Verify a frozen Stage 2 assembly

## Inputs and trust

Follow the [offline verification checklist](../../ops/paper/RUNBOOK.md#verification-checklist).
`ops/paper/verify_packet2_seal.py` reads a single absolute private bundle
directory. It never assembles evidence, starts a producer, reads an
account or writes into the tree. Only run it against synthetic fixtures.

```sh
python3 -IS ops/paper/verify_packet2_seal.py --bundle-dir "$work/packet"
```

Exit 0 emits one JSON line with `verified`, `synthetic`, `tier3_locked`,
`signoff`, `activation`, `git_rev`, `manifest_sha256` and `age_checked`.
Failure returns 1 with a fixed refusal on stderr and no evidence echo.
Compare the digest and revision against trusted values saved outside
the bundle. An unsigned, internally consistent replacement cannot be
distinguished from the original without an independent pin. A successful
verification grants no approval, activation, spending or order authority.

## Evidence contract

- Recompute the exact SHA-256 map from admitted reads. Manifest names
  never choose files to open. Reconcile the entire private directory
  inventory and recheck file identity, size and change time. Reject
  symlinks, hardlinked files, nonregular files, extra or missing entries,
  duplicate JSON keys, sensitive fields and drift.
- Apply the unchanged Stage 2 read-only morning and track readers.
  Require the frozen July 3, 2025 00:15 UTC morning clock and the five
  prescribed June 26–July 2 sessions on each track. Check adverse HOLD,
  healthy PASS, both confirmed GLD cycles, health pins, the matching
  Markdown and all 12 gate checks. Require READY_FOR_OWNER_REVIEW,
  UNSIGNED, activation false and Tier 3 locked. Preserve $500 total,
  $225 per sleeve, $50 reserve, $425 breaker, 0.000207247 BTC floor,
  10 bp drift limit and the $2,500 options lock with zero allocation.
- The manifest, gate, morning, soak, both soak tracks and health summary
  must agree on the full lowercase nonzero Git revision. The recovery
  selector and [v1 recovery transcript](FLEET-852.md) have fixed byte
  digests. Recovery has no revision field.
- Current v1 has no build version. Optional top-level `build_version`
  in the manifest, gate, morning, soak and health headers must be a
  nonempty printable string without surrounding whitespace. All supplied
  versions must match exactly. `--expected-build-version` also requires
  at least one carrying header.
- The manifest may carry one generation field (`generated_at_utc`,
  `generated_at`, `generated_utc` or `generation_utc`). Validate both
  that field and `--as-of-utc` when supplied. Use ISO UTC with whole
  seconds, optional 1–9 fractional digits and Z or +00:00. Only when
  both instants exist, require age from zero through `--max-age-hours`
  inclusive (default 24, positive integer). Otherwise `age_checked`
  is false. File modification times never supply a generation clock.
  Original shadow file metadata and ledger checks still apply.

## Offline verification

`ops/paper/test_verify_packet2_seal.py` uses disposable output from the
unchanged assembler. It checks read-only operation, refusal without
data disclosure, inventory, version and revision parity, recovery,
locks, session clock and exact age boundaries. The fixture helpers
compile the two offline Go binaries. The verifier itself needs neither.

The three suites passed all 30 tests on disposable local fixtures.
The verification command uses the same offline build constraints as
the assembler tests. No producer, gate, configuration or workflow changed.

```sh
python3 -m unittest ops/paper/test_verify_packet2_seal.py ops/paper/test_stage2_gate.py ops/paper/test_stage2_assemble.py
python3 scripts/diff_guard.py "$(git merge-base origin/master HEAD)" HEAD
```
