---
ticket: FLEET-792
issue: https://github.com/Zkrausman/Gelt/issues/594
scope: Offline verification of shadowfleet store.go event journals
tier3_locked: true
holdout_accessed: false
---

# Verify a shadow book from its journal

Use an offline copy of a single strategy journal. Keep the original writer
filename. The example assumes an existing private fixture directory.

```sh
gelt-shadow-fleet -op verify-journal -journal /tmp/fixture/btc-daily.jsonl -out /tmp/fixture/check.json
```

The journal must be an owned, single-link 0600 regular file. Both paths
must be clean and absolute under owned 0700 directories outside repositories,
without symlinks. The private fleet path restrictions also exclude protected
forward, Paper and sealed data paths. Optional `-out` requires a fresh,
non-hidden .json name. The command publishes the same newline-terminated
JSON as stdout via a synced 0600 temporary file and atomic no-replace rename.
It never invokes recovery, changes a journal, consults a snapshot, loads
credentials, collects data or starts a clock.

## Inputs and limits

The writer stores no manifest in its JSONL events. The CLI selects the
original manifest bytes by strategy ID from the executable's bundled
`manifests/*.json`, `manifests/daily/*.json` and `manifests/candidates/*.json`.
Unknown names fail closed. For custom strategies use
`shadowfleet.VerifyJournal(reader, shadowfleet.VerifyConfig{Manifest: raw})`
with the exact original manifest. Mode may be pinned to `replay` or
`live-forward`. By default the first state hash selects between replay
(enrollment at the first bar) and forward simulation (152 daily warmup
bars before enrollment). Both paths operate entirely in memory.

Every event must match the writer's canonical bytes, including the LF,
with a 64 KiB limit per line. Replay requires a complete ordered frame at
each UTC interval. It advances the existing strategy and checks the lowercase
SHA-256 of the canonical marshaled State through book.record. Book checks
cover basis, realized and unrealized P&L, peak and aggregate equity.
Independently post the recorded fills in exact money.Decimal, reconcile
ending cash and units per leg, and require the loss at the open mark to equal
fees plus slippage plus rounding dust exactly. Even offsetting changes to
receipt fields must match the writer.

The format commits to successive states. It has no previous-line digest,
signed head or trusted end count. A complete suffix removed at an LF boundary
or a bar change that leaves all computed states and fills identical cannot
be detected from this file alone. A successful report proves replay consistency
of the supplied bytes only.

## Reports and exits

- Exit 0 emits `valid: true`, integer `events`, last `state_hash` and
  `drift_usd` as the WireDecimal string `"0.00"`. Rounding occurs only after
  each exact check.
- Exit 1 on a bad event emits only `valid: false`, one-based `line_number`
  and `code`. No prefix receipt survives. Empty input fails at line 1.
- Exit 1 on a flag, confinement, file stability or report publication error
  gives no successful verification. Diagnostic messages omit journal data.

| Code | First failing check |
| --- | --- |
| TRUNCATED_JSON | Empty, incomplete, oversized, unreadable, malformed or noncanonical record, or invalid frame |
| HASH_MISMATCH | Wrong strategy configuration or canonical state digest |
| NON_MONOTONIC_TS | Backward, skipped or misaligned frame times |
| DUPLICATE_BAR | Repeated symbol in a frame or repeated frame time |
| NEGATIVE_BALANCE | Negative receipt amount, cash overdraft or inventory shortfall |
| CONSERVATION_DRIFT | Book invariant, value transfer, final balances or exact fill mismatch |

## Changed files and evidence

- `internal/shadowfleet/verify_journal.go` implements streaming verification.
  `internal/shadowfleet/verify_journal_test.go` compares synthetic writer
  output across five books, including a two-leg strategy, and checks
  forward warmup, interrupted reads, corrupt fills and state hashes.
- `cmd/gelt-shadow-fleet/main.go` reserves the operation before legacy
  dispatch. `cmd/gelt-shadow-fleet/verify_journal.go` confines input and
  publishes reports. `cmd/gelt-shadow-fleet/verify_journal_test.go` exercises
  main with a synthetic tape, all six failure codes and path refusals.
- `docs/specs/FLEET-792.md` records this contract.

The compiled CLI verified 185 synthetic daily frames of `ab-50-50`.
An independent SHA-256 calculation on the replay command's final state
matched `07dea2e88c49f7eaf4ab2151d3449c284aefd3f865e4b8157085e822d2364323`.
Two runs produced identical output and the report mode was 0600. Removing
only the last LF returned exit 1 with `TRUNCATED_JSON` on line 185.
Both input digests stayed unchanged. A Linux syscall trace showed read-only
journal access and no network calls. TestArchitecture measured 49/50
reachable packages, no new islands or layer inversions and zero M1, M2
or W findings.
