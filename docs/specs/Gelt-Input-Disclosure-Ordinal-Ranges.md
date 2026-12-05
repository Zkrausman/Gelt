---
title: Position ranges for long recorded input disclosures
status: candidate-pending-final-review-and-verification
baseline: 92ba3cd90fb7b98d612d6a5849afc9c19e6cd2b5
live_actions: none
---
# Recorded input disclosure position ranges

The existing full-sequence native disclosure showed up to 4,096 supplied
decoded values in one comma-separated paragraph. It gave a total and
preview count but no ordinal location within the complete sequence.

For expanded sequences only, the same values are now displayed in fixed
groups of up to 32 with explicit one-based position ranges, and a singular
position for a final one-value group. Groups include the preview positions
and preserve exact decoded display text, original values/order/counts, and
the existing summary and initially collapsed native disclosure. The first-12
preview and short (at most 12) sequence rendering remain unchanged. The
existing decoded-number precision warning still applies; position labels are
not new data, timestamps, persistent identifiers, or analytical conclusions.

## Changed files

- v2/web/app/research/evidence-detail.tsx: local expanded sequence ranges.
- v2/web/lib/research-view.test.ts: six representative boundary/maximum
  regressions and updated full-disclosure assertions.
- v2/IMPORT-MANIFEST.json: two corresponding existing V2 digests.
- docs/specs/Gelt-Input-Disclosure-Ordinal-Ranges.md: specification.

## Verification

Node 22.23.5: all six new cases failed on baseline (36 other tests passed).
Corrected focused tests passed 49/49; range labels, group boundaries,
repeated/negative/zero values, exact reconstructed sequence, preview and
native disclosure checks hold at 13, 32, 33, 64, 65 and 4,096 values.
Import verification passed. Human position-finding and assistive-technology
conformance have not been measured. No schema, stored record, data
acquisition, requests, analytics, provider, financial, strategy, access or
execution changes. Final independent reviews, pinned gates and hosted CI
remain separate.
