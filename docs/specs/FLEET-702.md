---
ticket: FLEET-702
base: 2c200803a4993bbead4a42c2e909dadc05d466ce
scope: documentation and local guidance
status: NOT_QUALIFIED
tier3_locked: true
route: ROUTE_SHADOW_ONLY
---

# Shared research context

## Scope and evidence

- [Hypothesis ledger](../research/HYPOTHESIS_LEDGER.md) indexes Batches
  1–18, their dispositions, universes, time boundaries, costs, returns,
  drawdowns and breaker evidence. The source links lead to historical
  reports. The status column guides intake and changes no runtime gate.
- The owner disclosed the original frozen barbell's single-shot failure
  in the FLEET-702 assignment. [FLEET-682](FLEET-682.md) supplies the
  protocol and synthetic checks only. No empirical receipt was used.
  The ledger leaves undisclosed metrics unreported and separates legacy
  overlap, the deciding window and the newer capped combination.
- [Fleet guide](../../cmd/gelt-shadow-fleet/AGENTS.md) follows the actual
  `collect-bars` operation, private file constraints and indicative quote
  limitations. [Options guide](../../pkg/options/AGENTS.md) separates
  Layer 1 model fields from exact Layer 2 money. [Research guide](../research/AGENTS.md)
  connects the cutoff, hypothesis registry and synthetic checks.
- Removed only the seven approved obsolete concept documents under
  `.llm-wiki/wiki/concepts`. No changes to the retained v2 specifications,
  dependencies, application code, services, orders, credentials or data.
  No campaign or Holdout evaluation was run.

## Verification

The ledger contains 18 ordered source rows. Local relative links resolve.
The committed Batch 18 JSON confirms 80 of 80 neighbors, worst DD
14.635810%, 737 overlapping slices per case and the separate 2022 ETF
account figures. The three guides measure 1407, 1303 and 1157 bytes in
the order below. All 16 tests in the research guide passed offline.

Repository searches for the old directory and seven basenames found no
active dependency in workflows, scripts or documentation. The existing
ignore rule is inert. Similar links in the roadmap and ZAR-212 report
point to retained ZAR specifications. The deletion set has seven paths.

```sh
test ! -e .llm-wiki
wc -c cmd/gelt-shadow-fleet/AGENTS.md pkg/options/AGENTS.md docs/research/AGENTS.md
go test -race -p 2 ./test/archcheck/...
```

Use the shared heavy-test lock for Go verification. The PR records the
reviewed tree, Linux test exits and exact-head CI.
