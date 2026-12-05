---
title: Disambiguate blank supplied input sequence headings
status: candidate-pending-final-review-and-verification
baseline: ee008ee0004327d6e00815be1dbd37b5ff47abbd
live_actions: none
---
# Blank supplied input disclosure positions

The research contract rejects exactly duplicated raw input names, but distinct
nonempty whitespace-only names remain valid. Previously both mapped to the
same blank display heading. When their sequence lengths matched, their
expanded disclosure summaries were indistinguishable.

Only the blank-name presentation changes: the label includes its one-based
position in the supplied input list, retaining the explicit no-non-whitespace
qualification. The same derived label appears in the existing input term and
its native disclosure summary. Nonblank names, units, original input
order/counts, exact stored values, preview/full sequence formatting, and
existing read-only evidence and access behavior remain unchanged. The
listed position is not a new identifier or verification of the input.

## Changed files

- v2/web/app/research/evidence-detail.tsx: one blank label expression.
- v2/web/lib/research-view.test.ts: schema-valid distinct blank-name
  regression with same-length sequences and an intervening nonblank input;
  existing single-blank expectation updated.
- v2/IMPORT-MANIFEST.json: two corresponding existing file digests.
- docs/specs/Gelt-Blank-Input-Disclosure-Positions.md: specification.

## Verification

Node 22.23.5: the new regression failed against baseline (35 other tests
passed), and captured markup contains two identical blank summaries.
Corrected focused suite passed 43/43, including existing headings, and
import verification passed. The fixture checks listed positions 1 and 3,
original order and distinct supplied values, count text, and retained record
bytes as serialized in the test. Full pinned gates and independent final
reviews remain separate. No schema, source, live data, access, financial,
strategy, execution or stored-record changes.
