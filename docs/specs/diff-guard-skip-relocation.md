---
ticket: FLEET-627
title: Preserve existing skips in intact Go test moves
base: ca93245651450b96f57d4b50bc29b27c16a5bb68
files:
  - scripts/diff_guard.py
  - scripts/test_diff_guard.py
  - docs/specs/diff-guard-skip-relocation.md
---

Git reports an intact move as a deletion and an addition when rename
detection is disabled. The guard now uses the same pair for both decisions.
The source keeps its deletion exemption. Only a proven `*_test.go`
destination bypasses `added_skip`. All other destination checks still run.

Pairing still requires a unique deleted and added blob, matching regular
file modes, test kind, eligible destination and matching Go platform selection.

## Verification

`python3 -m unittest scripts/test_diff_guard.py` passed all 20 tests.
The intact fixture reproduced the original skip rejection before the fix.
Temporary Git repositories also verify skip rejection on edited moves,
new and modified tests, ambiguous copies and nonstandard Go suite names.
An intact move into the BTC command still triggers the float64 check.
