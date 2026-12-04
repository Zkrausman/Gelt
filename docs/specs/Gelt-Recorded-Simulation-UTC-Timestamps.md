---
title: Explicit UTC semantics for recorded fixture timestamps
status: candidate-pending-final-review-and-verification
baseline: d0ea9e3f201b42df9e2f238313716d97c76c6104
live_actions: none
---
# Recorded fixture timestamp presentation

The existing recorded fixture view validates recordedAt and history occurredAt
as UTC datetime strings; the contract permits variable fractional precision.
The read-only viewer previously rendered them as bare text. The recorded
fixture header and each existing event list item now identify the respective
UTC role and use a semantic time element with the original exact value in
both text and dateTime. No conversion, rounding, sorting, deduplication or
change to the stored fixture is made. The existing recorded event labels,
listed order, zero-event and unavailable state messages, and disabled
controls are preserved. No event, result or chronological validation is
inferred. This is presentation of existing synthetic evidence only.

## Changed files

- v2/web/components/SimulationWorkspace.tsx: two timestamp renderings.
- v2/web/lib/simulation-empty-event-history.test.ts: two new schema-valid
  component regressions and an updated existing exact event-text assertion.
- v2/IMPORT-MANIFEST.json: corresponding two existing V2 digests.
- docs/specs/Gelt-Recorded-Simulation-UTC-Timestamps.md: specification.

## Verification

Node 22.23.5: both new cases failed on baseline (3 existing tests passed).
Corrected focused tests passed 21/21 including existing simulation panel,
heading, deselection and history UTC tests. Fixtures cover differing UTC
date/fractional values, preserved listed order and recorded data, no invented
event time for zero-event or unavailable views, and unchanged disabled
control. The import verifier passed. No schema, provider, live data,
financial strategy, simulation logic, account, execution or access behavior
changed. Final reviews, full pinned release gates and hosted CI remain
separate pre-publication requirements. No human or assistive-technology
conformance claim.
