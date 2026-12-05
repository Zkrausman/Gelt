---
title: Local returned research evidence availability filter
status: candidate-pending-final-review-and-verification
baseline: edc5d668c8542a8a332d89364ac62a6a91adbbe9
live_actions: none
---
# Local returned research evidence availability filter

The existing successful library response displays every returned item. An
explicit local selector offers All, Available, Missing, Corrupt and Unavailable.
It defaults to All and resets to All when a new library read starts. Filtering
only derives visible rows from the already-returned list; it neither fetches
data nor mutates the response, selected evidence or session state. Returned
items keep source order, and the existing full-list availability summary
receives the unchanged returned list. A displayed count states how many of
the returned records are shown. A filtered-empty nonempty list has distinct
wording inviting All; a genuinely empty returned library retains its existing
message. No authenticity, evidence validity or store completeness is inferred.

The original protected read path, busy/CSRF/item-availability inspection
conditions, selected detail, error/session/navigation clearing, and disabled
execution remain intact. The selector is shown only for a successful returned
list and cannot change inspection eligibility.

## Changed files

- v2/web/app/research/page.tsx: local filter selector and visible rows.
- v2/web/app/research/research.module.css: existing control style applied to select.
- v2/web/lib/research-unavailable-recovery.test.ts: test-only local state and
  callback interactions, filtered empty, genuine empty, fresh-read reset,
  source order/count/selection, disabled conditions and no transport.
- tests/research-browser/run.mjs: actual synthetic browser filter acceptance.
- v2/IMPORT-MANIFEST.json: three corresponding V2 file digests.
- docs/specs/Gelt-Research-Library-Availability-Filter.md: this specification.

## Verification

Node 22.23.5: the initial three new component interaction tests failed on
baseline because no filter existed (six existing tests passed). After the
correction and one additional explicit empty/busy test, the focused suite
passed 76/76 and the import verifier passed. Built protected offline
research browser acceptance passed: filter to missing yields zero of two
returned records, full counts and selected detail persist, All restores
both rows. Existing browser gates remained passing. No outside provider,
credentials, financial data, strategy, simulation/execution or access
changes. Final exact review and pinned gates/hosted CI remain separate.
