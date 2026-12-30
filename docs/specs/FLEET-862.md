---
ticket: FLEET-862
issue: 731
scope: Offline synthetic Stage 2 Packet 2 assembly
tier3_locked: true
activation: false
signoff: UNSIGNED
---

# Assemble a Stage 2 owner review packet

Run the [one-command workflow](../../ops/paper/RUNBOOK.md#assemble-unsigned-stage-2-packet-2-offline)
from a clean checkout. Inputs are the checkout HEAD, a trusted private
`--bin-dir` containing matching builds of `gelt-barbell-paper` and
`gelt-execsim`, and a new absolute `--out-dir` under a private parent.
Build provenance is an operator prerequisite. There is no input for
received evidence, broker settings, holdout data or an approval marker.

## Handoffs

1. Run the synthetic soak once. Its morning pipeline retains the original
   healthy inputs before cleanup. Compare soak stdout to the retained file.
2. Pin morning, soak and the last healthy opening manifest for
   `healthcheck.py --stage2-summary`. Check the emitted health bytes and
   keep the three source hashes for the [unchanged gate](FLEET-855.md).
3. Run `gelt-barbell-paper -verify-recovery-matrix` with the fixed
   [FLEET-852 selector](FLEET-852.md), network syscalls blocked and journal
   writes confined to temporary scratch. The expected SHA-256 covers the
   Go v1 JSON transcript including its newline, all eight closes, eight
   refusals, two dust deferrals, zero drift and the owner floor. A changed
   transcript requires independent verification against the Go test vectors.
4. Require gate exit 0, exact stdout and on-disk JSON agreement, matching
   Markdown, all 12 checks and `READY_FOR_OWNER_REVIEW`. Re-evaluate the
   original pins to enumerate only admitted files and check their identities
   through publication. A failed step returns nonzero. Discard partial trees.

## Output contract

The new 0700 directory contains `evidence/`, `review/stage2-gate.{json,md}`,
`recovery-selector.json`, `recovery.json` and the final 0600
`packet2-manifest.json`. Only the soak and health producers write inside
the exact-inventory evidence tree. The final file also serves as the
unsigned summary. Stdout is the same sorted, compact JSON plus one LF.

| Field | Meaning |
|---|---|
| `schema`, `synthetic` | `gelt.paper.stage2_assembly.v1`, true |
| `git_rev` | Full lowercase HEAD shared by the verified sources |
| `verdict` | `READY_FOR_OWNER_REVIEW` from the gate |
| `packet2` | Original `adverse` HOLD and `healthy` PASS |
| `signoff`, `activation`, `tier3_locked` | `UNSIGNED`, false, true |
| `sha256` | Relative path to lowercase SHA-256 of each other file's exact bytes |

Repeated serialization of the same frozen generation is byte-identical.
New runs preserve the original shadow device, inode and timestamp seals,
so their dependent hashes may differ. Compare validated outcomes and
the deterministic recovery bytes across runs. Authenticate each generation
separately. No result authorizes spend, qualification or Paper activation.

## Files and verification

- `ops/paper/stage2_assemble.py` orchestrates producers and publishes the manifest.
- `ops/paper/test_stage2_assemble.py` exercises fresh and frozen generations,
  failures, provenance loss, tampering, path isolation and locked controls.
- `ops/paper/RUNBOOK.md` documents operation and verification.
- `docs/specs/FLEET-862.md` records the contract and checks.

```sh
python3 -m unittest ops/paper/test_stage2_assemble.py ops/paper/test_stage2_gate.py
python3 scripts/diff_guard.py "$(git merge-base origin/master HEAD)" HEAD
```

The focused Linux run with the two offline Go 1.26.12 binaries built once
and reused across both modules reported `Ran 17 tests` and `OK`. The
runbook inventory and SHA-256 checks matched all 86 entries in the real
synthetic assembly. The recovery transcript matched the v1 test vectors
at `945a6378775f9a25fd014bedcca3e1d506e11125a3afb5d3b243bbfe5dba34f1`.
The PR records the committed-source checks and independent review.
