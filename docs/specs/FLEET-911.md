---
ticket: FLEET-911
issue: https://github.com/Zkrausman/Gelt/issues/823
base: b0c3f974e8c11ecd62c90bba4f98532bd5a4ab01
scope: Offline Stage 2 soak refusal diagnostics
tier3_locked: true
activation: false
holdout_accessed: false
---

# Stage 2 soak refusal diagnostics

The cause of the intermittent `stage=soak_adverse reason=CHECK_FAILED`
in [run 52817336855](https://github.com/Zkrausman/Gelt/actions/runs/52817336855)
and [run 52817359723](https://github.com/Zkrausman/Gelt/actions/runs/52817359723)
remains unknown. A failed collection unpack in a session and a malformed
drag report can both raise `ValueError`. Elapsed time alone cannot identify
which check refused.

## Scope and invariants

- `ops/paper/stage2_assemble.py` preserves the existing caught exception
  set, exit 1, empty stdout and default stderr of exactly
  `b"Synthetic Stage 2 assembly refused\n"`. Only `--diagnostic-reason`
  adds the fixed stage and reason line. The assembler never prints a
  traceback, path, argument, exception text or child stream.
- Track directory creation uses the `_setup` suffix. On refusal inside
  the drill, the assembler checks code object identities to distinguish
  `_sessions` and `_reports` from the remainder of the decision, including
  evidence checks, rehearsal and packet preparation (`_packet`). No frame
  contents are formatted. Both tracks retain their original names when
  the decision frame is absent.
- The rehearsal planner calls preflight inventory directly, so the typed
  `INVENTORY` refusal can escape. The fetch-only approval check does not
  run here. Preflight's normal `run` returns its internal refusals as data.
  Only a single exact string on a recognized refusal type can select a
  fixed refusal code. Unknown track refusals use `EXC_REFUSAL_OTHER`.
- Track fallbacks distinguish readiness holds from ordinary value errors,
  key errors from other lookup errors, and type, runtime, arithmetic and
  subprocess errors. Timeouts and called-process failures keep their
  specific codes. Unclassified caught errors retain `CHECK_FAILED`.
- `test/shadow_e2e/packet2_seal_e2e_test.go` matches the whole two-line
  diagnostic and captures only the fixed stage and reason. The common
  strict five-second replay limit, all negative controls and seal checks
  remain intact. No producer, approval rule or network isolation changed.

## Synthetic evidence

`ops/paper/test_stage2_assemble.py` exercises exact output with the flag
off and on, canaries, unknown and malformed refusals, missing seals, and
both decision tracks. After a valid KPI result, malformed drag JSON,
an empty object and a noncanonical decimal produce `EXC_VALUE_ERROR`,
`EXC_KEY_ERROR` and `EXC_HOLD` respectively in the reports phase.
`TestAssemblyDiagnostic` covers every new token and rejects unlisted
stages or reasons, path suffixes and extra lines.

The seven Python diagnostic and KPI tests passed. A source comparison
found the same 69 fixed reasons in Python and the Go filter. The PR
records the compiled verification and independent review against the
frozen revision.
