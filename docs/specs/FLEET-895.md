---
ticket: FLEET-895
issue: 798
base: a04e47589e825d27e28a38d6ecae76a02924ec33
tier: 1
evidence: synthetic
tier3_locked: true
activation: false
signoff: UNSIGNED
---

# Unsigned Packet 2 owner review

## Run offline

Use the [Stage 2 Linux prerequisites](../../ops/paper/RUNBOOK.md#assemble-unsigned-stage-2-packet-2-offline).
Start from a clean checkout with trusted offline builds of `gelt-barbell-paper`
and `gelt-execsim` at HEAD. Supply an absolute private bin directory with
regular files only, mode 0700 for the directory and both executables.
Choose a fresh output name under a separate private parent. No account,
credentials, market data, network access or approval marker is needed.

```sh
set -eu
umask 077
work=$(mktemp -d /tmp/gelt-review-XXXXXXXX)
python3 -IS ops/paper/stage2_seal_report.py --bin-dir "$bin" --out-dir "$work/report" > "$work/receipt.json"
cmp "$work/receipt.json" "$work/report/owner-review-summary.json"
python3 -IS ops/paper/verify_packet2_seal.py --bundle-dir "$work/report/packet"
```

## Read the result

Require exit 0. The private report directory contains the unmodified
assembly under `packet/` and two mode 0600 files alongside it.
`owner-review-summary.json` matches stdout byte for byte.
`owner-review-summary.md` lists the same revision, manifest SHA-256,
12 gate results, fixture decisions and hard limits on one page.
The adverse gate passes because the adverse fixture correctly remains
on HOLD. The healthy fixture passes. Neither grants trading authority.

The runner checks the assembler's manifest bytes against disk and the
independent verifier's exact receipt against those bytes and checkout
HEAD. It reads the gate through the manifest digest, checks all locks
and adds the two $225 sleeves and $50 reserve with decimal arithmetic.
The $500 total, $425 breaker and 0.000207247 BTC floor remain fixed.
The packet is synthetic, UNSIGNED, inactive and Tier 3 locked. There is
no freshness claim or authorization to spend, sign or launch.

The verifier checks the entire packet again after publication. Extra
entries inside the packet would break its inventory. Keep the summaries
outside it and save the digest and revision independently. An unsigned
summary cannot authenticate a substituted generation.

## Refusal and tests

Exit 1 prints a fixed refusal on stderr without disclosing child output.
The runner removes partial summaries through the original directory
descriptor. Treat any interrupted packet as diagnostic only and retry in
a fresh directory. Existing output trees are never reused.

- `ops/paper/stage2_seal_report.py` runs the unchanged assembler and independent verifier and publishes the two summaries.
- `ops/paper/test_stage2_seal_report.py` runs the CLI on disposable compiled fixtures, rechecks the packet and injects assembly, verification and publication failures.
- `docs/specs/FLEET-895.md` records usage, safety boundaries and evidence.

```sh
python3 -m unittest ops/paper/test_stage2_seal_report.py ops/paper/test_verify_packet2_seal.py
python3 scripts/diff_guard.py "$(git merge-base origin/master HEAD)" HEAD
```
