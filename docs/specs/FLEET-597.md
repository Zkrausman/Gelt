---
ticket: FLEET-597
scope: offline datalake regression tests
base: 4f4582e167a246fb8ea0c954a4df384985292749
---

# Datalake corruption and gap alignment

`research/datalake/test_corruption_and_gaps.py` exercises the CLI with
a temporary lake, a fixed UTC clock and an in-memory replacement for the
provider module. This spec (`docs/specs/FLEET-597.md`) records the results.
Production modules are unchanged.

- Four observations in eight hourly slots spanning leap day preserve
  leading, interior and trailing gaps. Audit and export report the exact
  half-open intervals. No split is exported and no bars are imputed.
  An empty response publishes nothing. An off-grid bar leaves its slot open.
- Reversed timestamps, duplicate instants with different offsets, zero
  or negative OHLC fields and negative volume block publication. Valid
  OHLC with zero volume passes and the observed zero survives export.
- An independently calculated SHA-256 matches the canonical manifest.
  Changing the recorded count while retaining the old digest causes a
  catalog error and CHECKSUM on export. This checks integrity only.

## Verification

```sh
python3 -m unittest research/datalake/test_corruption_and_gaps.py
python3 -S -m unittest research/datalake/test_corruption_and_gaps.py
```

Both runs passed all nine tests with exit 0 and sockets disabled.
The second run also excluded site packages.
