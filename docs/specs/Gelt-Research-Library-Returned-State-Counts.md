---
title: Explicit returned research-library state counts
status: candidate-pending-final-review-and-verification
baseline: af005d8db02836812c66e43c9908f5d091667c7c
live_actions: none
---
# Returned research-library state counts

A successful research library response supplies items marked available,
missing, corrupt or unavailable. Its existing availability summary reports
only the marked-available total. The detail now also reports counts for all
four supplied states, in a fixed order including explicit zeros and the
successful-empty case. Each returned item contributes once. The original
empty/nonempty summary, recheck-on-selection notice and non-verification
wording are preserved. These are counts of the returned list only, not
evidence of store completeness, authenticity, or valid evidence.

The list response schema, selection conditions, protected read behavior,
unavailable response shape and existing item rows are unchanged. No new
actions or data access are introduced.

## Changed files

- v2/web/components/ResearchLibraryAvailability.tsx: count supplied states.
- v2/web/lib/research-library-availability.test.ts: seven deterministic
  synthetic regressions for individual states, mixed and empty lists,
  explicit zero counts and unchanged supplied items. The successful-empty
  assertion still requires the exact original message paragraph.
- v2/IMPORT-MANIFEST.json: two corresponding existing file digests.
- docs/specs/Gelt-Research-Library-Returned-State-Counts.md: specification.

## Verification

Node 22.23.5: seven new tests reproduced missing state counts on baseline
(11 existing tests passed); the corrected component passed all 18/18 tests.
The import verifier passed. No provider, credentials, stored data, schema,
financial, execution or access behavior changed. Final independent reviews,
pinned gates and hosted CI are separate pre-publication requirements.
