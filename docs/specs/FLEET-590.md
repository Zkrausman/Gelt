---
ticket: FLEET-590
base: 7b5e9f4c1901bca32512f4aa84695edc466d5024
scope: offline test relocation
activation: false
---

# Move test-only packages outside the production import graph

| Previous tree | New tree | Contents |
| --- | --- | --- |
| `internal/bench` | `test/bench` | Benchmarks, baselines, budget checker and Python tests |
| `internal/proptest` | `test/proptest` | Money, rules and bar properties and fuzz seeds |
| `pkg/options/replay` | `test/options_replay` | Pricing, risk and payoff tests, platform helpers and synthetic SPY fixture |

The ten Go test files retain their package declarations and Git blobs.
Of the 17 moved files, only the replay README changed its contents to
point to the new test command. The other changes are this spec and the
[architecture map](../ARCHITECTURE_MAP.md). No production import, guard,
workflow, dependency or verification script changed.

## Reachability

| Check | Before | After |
| --- | --- | --- |
| `python3 scripts/diff_guard.py BASE REV` | `base=12 head=12 new=0` | `base=12 head=9 new=0` |
| `go test -p 2 -count=1 -v -run '^TestArchitecture$' ./test/archcheck` | `current=35/47 islands=12 new=[]` | `current=35/44 islands=9 new=[]` |

BASE is the pinned commit above. REV is BASE before the move and the
candidate afterward. Reachability rose from 74.5% to 79.5% because three
test packages left the denominator. All 35 reached packages stayed reachable.

## Linux verification

With Go 1.26.12 and the three package paths in table order, both
`go test -p 2 -count=1 -list .` and `go test -p 2 -count=1 -v -bench . -benchtime=1x`
produced matching inventories before and after. The lists contained 13 tests,
six fuzz targets and six benchmarks. All six benchmarks completed one iteration
each. The 70 named outcomes including subtests and seeds matched (69 passes
and one skip). No local recorded capture was supplied. Both verbose runs showed

```text
--- PASS: TestSyntheticOptionChainReplayPricingRiskAndPayoff (0.00s)
--- PASS: TestSyntheticMissingObservationFailsClosedAndRepeatably (0.00s)
--- SKIP: TestOptionalLocalRecordedCapture (0.00s)
```

All six packages passed `go test -p 2 -count=1 ./test/...`. The replay
README command passed, as did eight budget tests under `test/bench` and
23 guard tests in `scripts/test_diff_guard{,_edges}.py`.
