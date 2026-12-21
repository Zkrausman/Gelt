---
ticket: FLEET-517
scope: offline fixture translation and claim verification
profile: crypto-rules/v1
---

# Offline translation traces

Only translation failures may supply feedback. A claim mismatch, missing
replay evidence or economic outcome ends the attempt sequence. Invented examples
cannot qualify. No provider, spending, order or promotion authority.

## Changed files

Under `research/intake/`, `feeds.py` defines the extractor boundary and
`batch.py` returns the validated CLI receipt for reuse. `harness.py` checks
citations, compiler results and causal decisions, then validates JSONL.
`fixture/claims.jsonl` supplies four invented examples. `test_harness.py`
covers the command, trace schema, failures and bounds. `README.md` gives
the commands and measurement definitions. This spec records delivery.

## Evidence

The test oracle requires five lines for four papers, including one compiler
rejection before repair. The two scored bars can check a particular signal
and cash flows only. The example citation is copied from the existing packet.
It does not substantiate these invented claims. FLEET-467, FLEET-509 and
FLEET-515 retain their separate owner gates.

The CLI produced byte-identical traces twice. The rejected operator yielded
`invalid_rules` and attempt two matched. The counterclaim failed direction
and turnover (997506234 gross units against 1000000000 starting units).
All four harness tests and five existing intake tests passed locally.
