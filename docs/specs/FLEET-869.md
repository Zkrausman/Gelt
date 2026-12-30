---
ticket: FLEET-869
issue: 750
base: 925217814b99f6add4457ab7b98ca16e7b7599c4
scope: Offline synthetic Stage 2 Packet 2 assembly
evidence: synthetic
tier3_locked: true
activation: false
signoff: UNSIGNED
---

# Confirm the final exposure on both synthetic soak tracks

## Evidence boundary

The standalone soak deletes its journals on return. The assembler calls
the same soak decision and retention functions once per generation, keeping
the original private scratch directories until the companion checks finish.
For each track it runs the pinned Paper binary with the final session's
independent shadow row and the corresponding original publisher journal.

```text
gelt-barbell-paper --audit-paper-drift <track>/2025-07-02/shadow.jsonl --confirmed-cycle <track>/publisher
```

The [confirmed-cycle command](FLEET-866.md) checks only the latest
settled cycle. The cumulative shadow would include unrelated orders.
Seccomp blocks networking. Landlock grants read-only access to the two
inputs, with runtime and executable access. The assembler checks file
identities across the call. It accepts no external journal path and
exports no journal, claim, marker or environment file.

## Receipt and refusal rules

The unsigned [assembly manifest](FLEET-862.md) adds `confirmed_cycle`
with two decoded command receipts. Each requires one final GLD sale with
the matching client order ID, strategy and UTC bar, zero unmatched shadow,
`fail_closed: false` and no recommendation or error. The $150 fill against
a $149.85 shadow and $150 decision price gives −10 bps signed drift for
a sale and zero fee difference. The fixture therefore requires exactly
10 bps absolute drift, the inclusive policy limit.

| Track | Intended and filled USD | Completion bps | Unfinished USD | Packet 2 |
|---|---:|---:|---:|---|
| adverse | 225.00 | 10000.00 | 0.00 | HOLD |
| healthy | 75.00 | 10000.00 | 0.00 | PASS |

Require the exact decimal strings, including zero shortfall bps. A rounded
completion ratio cannot excuse a sub-cent residual. Nonzero exit, stderr,
missing, duplicate or unexpected fields, inconsistent amounts, changed
inputs or wrong order identity prevent manifest publication. Recheck the
receipts against the pinned soak during sealing. Discard an interrupted
generation. These receipts cover only the final sales. The earlier adverse
partial, crash replay, breaker and HOLD remain visible.

No change to canonical gate JSON or Markdown, the 12 checks,
`READY_FOR_OWNER_REVIEW`, the 0.000207247 BTC owner floor, or any authority.
No broker connection, credentials, historical data, holdout, spend,
activation or deployment.

## Changed files and verification

- `ops/paper/stage2_assemble.py` runs the companion and seals both receipts.
- `ops/paper/test_stage2_assemble.py` checks two fresh generations, frozen
  serialization, actual Go command output and injected failures.
- `ops/paper/RUNBOOK.md` adds the operator checks. This spec records the
  contract in `docs/specs/FLEET-869.md`.

```sh
python3 -m unittest ops/paper/test_stage2_assemble.py ops/paper/test_stage2_gate.py
python3 scripts/diff_guard.py "$(git merge-base origin/master HEAD)" HEAD
```

All 21 focused Linux tests passed using the two offline Go 1.26.12
builds. Both final receipts matched the table. The gate still passed
12/12 on complete evidence. A valid-looking receipt with a failed process,
a changed journal, swapped tracks and an unfinished amount of
$0.0000000000001 all failed closed. See the PR for committed checks.
