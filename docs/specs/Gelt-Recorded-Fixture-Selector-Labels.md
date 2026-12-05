---
title: Disambiguate recorded fixture selector labels
status: candidate-pending-final-review-and-verification
baseline: 86745b64d6598aa5952106fa34ef176c9ccde2e6
live_actions: none
---
# Recorded fixture selector labels

The recorded view list provides a stable recorded view ID and a label;
labels need not be unique. The selector previously showed only the label,
so distinct returned entries with the same label could be indistinguishable.
Each option now displays the supplied label followed by its already-exposed
recorded view ID. The ID is present in the original response and selected
fixture header; this adds no data or authority.

Option values and keys remain the supplied IDs. Source order, placeholder,
disabled conditions, existing selection/deselection and protected reads
are unchanged. No mutation of returned fixtures, parsing or sorting is
introduced. This is read-only presentation of recorded synthetic evidence.

## Changed files

- v2/web/components/SimulationWorkspace.tsx: one option text expression.
- v2/web/lib/simulation-selection-clear.test.ts: two regressions for
  duplicate labels, source order, exact values and the existing mocked
  selection read, plus updated deselection text expectation.
- v2/IMPORT-MANIFEST.json: two corresponding existing V2 digests.
- docs/specs/Gelt-Recorded-Fixture-Selector-Labels.md: specification.

## Verification

Node 22.23.5: both new regressions failed on baseline (3 existing tests
passed). The corrected focused suite passed 22/22 and import verification
passed. Tests use schema-valid fictional saved-list items and the existing
component state seam; the request function is mocked, and real transport
is asserted unused. Full pinned and hosted release gates and fresh final
reviews remain separate. No provider, broker, financial strategy, simulation
execution, stored-data, access or operational behavior changed.
