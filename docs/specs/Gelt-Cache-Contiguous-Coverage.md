---
title: Contiguous cache coverage metadata
status: candidate-pending-final-review-and-verification
baseline: 43edb7d80c1a1845c104c300eda14cd934b7e17d
implementation: d135d5aae0985cc598c6f3b3cfe7d566f7a198cf
live_actions: none
---
# Contiguous cache coverage metadata

The generic cache uses one interval in feature_meta per key. A successful
fetch covering a disjoint interval must not imply that the gap has been
fetched. This change retains the latest interval when disjoint, and expands
the stored interval only when the old and new requests overlap or share an
endpoint. This is conservative: an earlier disjoint range may require another
fetch. Existing observation rows are neither deleted nor rewritten by this
change; the existing transaction and insertion behavior are preserved.

Previously incorrect persisted coverage metadata is not repaired or migrated.
The change prevents the documented false expansion on subsequent cache updates;
it does not establish the correctness of historical metadata, completeness of
stored observations, or the health of any real provider or source.

## Changed files

- pkg/data/cache.go: overlap condition and explanation.
- pkg/data/cache_test.go: in-memory SQLite regression, fictional exhibit-panel
  observations and no external provider calls.
- docs/specs/Gelt-Cache-Contiguous-Coverage.md: delivery specification.

## Verification

On December 4, 2026, Go 1.26.1 reproduced the original fault against the exact
master cache source with the new regression test: both request-order cases
failed because the middle request falsely returned an empty cached result.
The same tests on the corrected source passed, including both overlap/shared
endpoint cases, repeat middle hit and genuinely empty covered subrange. The
existing focused cache suite also passed. Full required release verification
and fresh final review are separate pre-publication gates.
