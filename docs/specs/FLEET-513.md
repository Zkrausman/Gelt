---
ticket: FLEET-513
scope: offline candidate intake and optional public RSS metadata
profile: crypto-rules/v1
---

# Offline candidate batch

The [intake runbook](../../research/intake/README.md) gives the exact fixture
pins, commands and ranking policy. Network access requires an explicit feed.
Only scored PASS receipts on an explicitly authorized native tape can rank.
A rejected plan describes its own selection. Only a source confirmed by the
qualifier can identify the shared tape. A synthetic run never qualifies.

## Changed files

Under `research/intake/`, `batch.py` reuses FLEET-511 validation, batches
FLEET-498 receipts through `compile/main.go` and runs the FLEET-499 CLI.
`feeds.py` limits optional RSS reads and serializes them across invocations.
`fixture/plan.json` and `fixture/tape.json` exercise the native format with
invented data. `test_batch.py` covers the entry point and loopback behavior.
`README.md` documents operation. This file records delivery.

## Verification evidence

The offline smoke produced identical JSON and Markdown across repeated
runs, with two scored fixture bars and no qualified rank. The pacing
regression covered sequential and overlapping invocations. A separate
two-process stub test measured 3.25 seconds between request starts.
The mixed-source regression uses invented contract inputs to exercise a
native-format PASS beside an invalid_native_tape rejection. It establishes
ranking isolation only. No live sources, models, orders or promotion.
