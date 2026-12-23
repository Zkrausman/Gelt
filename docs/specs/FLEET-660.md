---
ticket: FLEET-660
base: b0a00366bdc57644c79e61d4bdd45ec014c31d2e
scope: offline package graph tests
tier3_locked: true
activation: false
---

# Package layer ratchet

`test/archcheck/graph_test.go` adds 78 lines including the rank table.
It reuses the existing active Go package graphs. Exact package paths
map to foundations (0), rules and data (1), accounting and strategy (2),
lifecycle and shadow (3), or adapters and wiring (4). Every command
under gelt/cmd/ has rank 5. Unknown head vertices fail the test, including
isolated packages and packages seen only as import destinations.

Upward edges have a smaller importer rank than dependency rank. The
merge-base graph grants one allowance per exact directed package pair.
The head spends those allowances independently. Removing an inversion
cannot pay for a replacement. Once a removal reaches the merge base,
reintroducing that edge fails. Sorted base, current and new lists expose
legacy debt without a fixed allowlist. Existing island and source checks
are unchanged.

`test/archcheck/negative_test.go` exercises classification, nested
packages, both endpoints, equal and downward imports, replacement of
either endpoint, shrinking totals and removal followed by reintroduction.
`docs/specs/FLEET-660.md` records the behavior and timings.

## Local evidence

Ran `go test -p 2 -count=1 -v -race ./test/archcheck/...` under the shared
build lock. The existing TestArchitecture took 1.49 s before the change.
A patched run took 1.51 s and the suite took 2.658 s. Within that run,
classifying the two parsed graphs, sorting and comparing the edge budgets
took 194.492 microseconds. The 200 ms target applies to the added work.
These are single-run timings and include no change to existing test limits.

The merge base and head each had 15 upward edges, zero new inversions,
zero unclassified packages and nine existing islands with new=[].
M1=0, M2=0, W=0, 17=0. The existing L finding remains.
No production files, dependencies or deployment settings changed.
