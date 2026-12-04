---
title: Explicit UTC semantics for recorded research evidence times
status: candidate-pending-final-review-and-verification
baseline: d5eff7aecb6bc624e9e35cc3ba83577dd6a0e008
live_actions: none
---
# Recorded research evidence timestamps

The existing stored-record contract validates produced and imported times as
UTC ISO strings with millisecond precision. Previously the recorded evidence
detail header rendered both as bare text. Each now has an explicit UTC role
label and a semantic time element whose visible value and dateTime attribute
are exactly the supplied string. No timezone conversion, rounding, reordering,
deduplication, or stored-record change is made. Produced and imported retain
distinct roles even when their values are equal. The labels do not imply
verified producer execution or chronological validation beyond the existing
contract.

## Changed files

- v2/web/app/research/evidence-detail.tsx: two header timestamp renderings.
- v2/web/lib/research-view.test.ts: two schema-validated fictional rendering
  regressions, including exact milliseconds across a UTC date boundary and
  equal supplied values.
- v2/IMPORT-MANIFEST.json: two existing digests updated.
- docs/specs/Gelt-Research-Evidence-UTC-Timestamps.md: delivery specification.

## Verification

Using Node 22.23.5, both new regressions failed on baseline (33 other tests
passed). The corrected component and existing history timestamp tests passed
43/43; the import verifier passed. The fixtures verify exact visible strings
and dateTime attributes, distinct roles and retained record data. No schema,
stored data, timezone configuration, provider, account, financial,
execution or access behavior changes. Final reviews and pinned gates remain
separate pre-publication requirements. No human or assistive-technology
conformance claim.
