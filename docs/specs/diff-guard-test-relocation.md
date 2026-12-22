---
ticket: FLEET-624
base: 06b2ad7c94b35729eb2fcbb66a22f683310fb0d6
scope: offline diff guard
activation: false
---

# Intact test relocations

`scripts/diff_guard.py` matches a deleted test to a single added test by
full Git blob ID. Identical bytes preserve every function and body without
language-specific parsing. Both paths must use the same test family, with
the same extension for test/spec suites and identical regular-file mode.
Hidden destinations and Go paths under vendor, testdata or underscore-prefixed
components are excluded. Missing, edited or ambiguous matches retain the
existing delete rule and approval handling. The destination still runs
through all ordinary added-file checks, including Skip.

`scripts/test_diff_guard.py` invokes the CLI against local temporary Git
commits. It covers all five naming patterns, deletions, removed Go tests,
benchmarks and fuzz targets, removed Python tests, a changed body, invalid
destinations, ambiguous copies and the skip check. These fixtures check
file identity and naming. They do not prove runtime discovery by a test runner.

## Verification

From the checkout root, `python3 -m unittest scripts/test_diff_guard.py`
reported the following on the correction.

```text
..............
----------------------------------------------------------------------
Ran 14 tests in 4.076s

OK
```

This note is `docs/specs/diff-guard-test-relocation.md`. No test files
were relocated in the project.

## Review correction

The review identified that a new Go filename can narrow platform selection.
The guard now compares implicit OS and architecture constraints using Go
1.26 filename rules. The name tables were checked against Go 1.26.12
`internal/syslist` and should be rechecked on toolchain upgrades. A matching
Linux/amd64 rename passes. Introducing or changing a constraint fails.
The final `python3 -m unittest scripts/test_diff_guard.py` run reported

```text
...............
----------------------------------------------------------------------
Ran 15 tests in 4.735s

OK
```
