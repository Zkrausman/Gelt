---
title: Explain retained research detail outside its active list filter
status: candidate-pending-final-review-and-verification
baseline: 95b6f4b1b15670377d817f1f76d0a4d2196c8715
live_actions: none
---
# Retained research detail outside its active filter

The availability filter deliberately preserves already-selected evidence
detail even when its corresponding list row is hidden. Previously the
displayed detail did not explain that distinction.

A local derived condition now displays a short notice immediately before
available detail only if the selected evidence ID exists in the actual
successful returned list but no matching row is visible under the active
filter. It does not claim that a detail absent from the returned list was
filtered, or show the notice for missing/cleared detail, a visible matching
row, or All. The notice explains that detail is retained and All restores
the listed row. It introduces no action or request.

## Changed files

- v2/web/app/research/page.tsx: derived notice condition and display.
- v2/web/lib/research-unavailable-recovery.test.ts: positive and negative
  neutral component interaction regressions.
- tests/research-browser/run.mjs: two additional actual filter assertions.
- v2/IMPORT-MANIFEST.json: two corresponding existing V2 digests.
- docs/specs/Gelt-Research-Filtered-Detail-Notice.md: specification.

## Verification

Node 22.23.5: positive regression failed on baseline (11 other tests
passed); corrected focused suite passed 73/73 and import verification
passed. Built offline protected research browser acceptance passed,
including notice shown while the row is hidden, retained selected
detail/counts, and notice removed when All restores the rows. No
new data requests, schema, access, provider, financial, strategy,
execution, stored-record or session behavior changes. Final independent
reviews, pinned gates and hosted CI remain separate requirements.
