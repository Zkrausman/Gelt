---
ticket: FLEET-514
scope: Linux offline BTC/USD manifest replay
evidence: synthetic
activation: false
---

# Replay pinned strategies against one OHLCV tape

The [fixture guide](../../cmd/gelt-books-fixture/REPLAY.md) documents the
CLI, input schema, rounding and timing assumptions. The sample manifest
pins momentum, ROC and BRK150. Each strategy uses a separate FLEET-500
journal. Only completed, contiguous history available at decision time
can advance that strategy. Missing or delayed bars produce gap events.
Invalid pins, ambiguous input, out-of-order timestamps and broken locks
halt replay.

FLEET-501 transitions use settled synthetic evidence. Commitments and
reserves count against one $90 ceiling. A pause affects one book. Global
Stop prevents new activity and retains holds. The owner floor stays
outside managed lots. Restart reopens the synced journals before the
selected input row and rebuilds indicator history from the earlier rows.
M36 reads the recovered state.

## Changed files

- `pkg/shadow/replay_tape.go` and `replay_tape_test.go` parse and test
  JSON and JSONL bars, exact decimals, cadence and knowledge times.
- `cmd/gelt-books-fixture/main_linux.go`, `manifest_linux.go` and
  `replay_linux.go` dispatch the CLI, validate inputs and run the books.
- `cmd/gelt-books-fixture/manifest_linux_test.go`, `testdata/manifest.json`
  and `REPLAY.md` provide entry-point tests, pinned inputs and usage.
- `docs/specs/FLEET-514.md` records the delivery scope and evidence.

## Synthetic evidence and non-goals

Generated BTC/USD fixtures exercised five-minute, hourly and daily input.
The CLI produced identical bytes on repeat runs and restarts before rows
216, 217, 218, 219 and 241. ROC promoted and later paused on drift with
$10 still reserved. Tests also covered competing reservations, global
Stop, manual pause, missing locks and equivalent decimal and exponent
volumes. The single independent review identified the exponent defect.
The regression failed before correction and passed afterward.

All gate attestations and fills are invented. Tape origin is a caller
declaration. This work establishes no native qualification or performance
claim. It makes no broker requests, submits no external orders and grants
no spend, service launch or Tier 3 access.
