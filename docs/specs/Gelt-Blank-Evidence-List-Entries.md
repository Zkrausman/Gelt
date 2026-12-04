---
title: Explicit labels for blank supplied evidence list entries
status: candidate-pending-final-review-and-verification
baseline: 8332a3c8ec5d3c078533aa1ff751860783f157e0
live_actions: none
---
# Blank supplied evidence list entries

The stored-record contract accepts nonempty strings that may contain only
whitespace. Research evidence assumptions, recommendation reasons and
limitations previously rendered those strings as visually empty list items.
Each whitespace-only entry now shows a field-specific blank label with its
one-based position in the existing list. Nonblank text, including surrounding
whitespace, remains unchanged. Counts, order, list semantics, the supplied
record, and existing checks and recommendation status are preserved.
The labels disclose blank supplied text; they do not infer content,
verification, missing records or permission to act.

## Changed files

- v2/web/app/research/evidence-detail.tsx: three list rendering expressions.
- v2/web/lib/research-view.test.ts: three schema-valid synthetic rendering
  regressions, including mixed and all-blank lists.
- v2/IMPORT-MANIFEST.json: two corresponding existing file digests.
- docs/specs/Gelt-Blank-Evidence-List-Entries.md: delivery specification.

## Verification

At baseline, two new cases failed because the expected visible labels were
absent (31 passed, 2 failed). On the corrected source all 33 tests in
research-view.test.ts passed, using Node 22.23.5. The import verifier passed.
The fixtures verify original order/count, whitespace-only variants, nonblank
text and unchanged supplied record. No schema, runtime, provider, financial,
execution, access, or stored-data changes were made. Final independent review,
full pinned gates, and hosted CI are separate pre-publication gates. No human
or assistive-technology conformance claim.
