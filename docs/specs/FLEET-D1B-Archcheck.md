---
ticket: FLEET-579
title: Test-only architecture checks
scope: Tier 1 offline verification
activation: false
status: pending-ci
---

# Architecture checks

Run from the Linux repository root with full Git history and a local
`origin/master` reference. Add `-v` for individual findings and counts.

```sh
GOFLAGS=-buildvcs=false GOTMPDIR=$HOME/.cache/gotmp GOMAXPROCS=2 \
  go test -p 2 -count=1 ./test/archcheck/...
```

## Files and behavior

- `test/archcheck/graph_test.go` reads the current tree and a local Git
  archive of the merge base. Actions PR merges use both parents. Actions push
  builds use the event's previous commit. Missing history fails the check.
  The graph uses Linux build constraints and both optional command tags,
  counts test-only packages and traverses production imports from the eight
  command roots. A new island includes an old package losing its last edge.
  The existing `testdata/wiring_debt.txt` is read-only. At most three unique
  current islands may be documented with a FLEET ticket and an exclusive
  UTC expiry. No row authorizes an island.
- `test/archcheck/rules_test.go` parses production declarations under
  cmd, internal and pkg. It resolves local types, traces float-derived
  expressions into monetary sinks, checks wire fields, scales, rational
  strings and conversion errors, and locks runtime imports and execution
  entry points. All server Go files, including Cobalt variants, are scanned.
  The dashboard exception covers the existing handleShadow total_pnl_usd
  field and conversion only.
- `test/archcheck/retry_test.go` checks direct mutating request loops
  against bounded attempts, a context deadline, an immutable pre-loop key
  and a Retry-After delay with cancellation.
- `test/archcheck/fixtures_test.go` exercises isolated Go snippets and
  in-memory graphs. It never executes the snippets.
- This spec records the measured result. No production packages, module
  files, workflows or manifests change.

A finding is compared by rule, file, enclosing symbol, diagnostic and
source text, including multiplicity. Identical production trees share one
analysis. The checker reports baseline candidates even when unchanged.
These are conservative static checks. Local type resolution uses stubs
for external packages. Expression tracing and retry checks recognize
direct source patterns and cannot establish arbitrary interprocedural
flows, runtime dispatch or path-sensitive proof. Input DTOs and loops
that send different payloads can also be flagged. Ordinary build and
review gates remain necessary.

## Evidence

At merge base `338fbbc2ee3e4ead36318d505ae9b1a40f199e0f` the production
source matched the candidate. The scan returned these baseline counts.

| Rule | Findings | Interpretation |
| --- | ---: | --- |
| M1 | 13 | Float declarations, arithmetic and conversions in exact scopes |
| M2 | 63 | Includes Decision.Close in Metrics.match at metrics_linux.go lines 41 and 47 |
| W | 29 | Includes nine tracked #328 sites and conservative boundary candidates |
| 17 | 1 | Multi-turn POST loop in pkg/agent/antigravity.go line 57 |
| L | 1 | Existing order route in cmd/gelt-btc-paper/market_linux.go line 21 |
| G | 18 | 29 of 47 packages reachable at the base |

The #328 sites remain visible in verbose output. They cover
`pkg/shadow/shadow.go` lines 61–63 and `pkg/thesis/thesis.go` lines 118–120
for AvgWin, AvgLoss and MaxDrawdown, `pkg/server/server.go` lines 174–175
for handleRisk qty and unrealized_pnl, and `pkg/server/leaderboard.go`
line 114 for benchmarkRow max_drawdown.

The baseline islands under `gelt/internal/` are accounting, aismoke,
aistage1, bench, metrics, observer and proptest. Under `gelt/pkg/` they
are agent, ai, options/replay, orchestrator, portfolio, reportdir,
sentiment, server/auth, strategies/offlinefixture, telemetry and thesis.

Seven negative fixtures reproduced the review findings before correction.
They cover a float-derived exact return, nested external snapshots, an
ignored error inside a fallthrough branch, empty and uninitialized retry
keys, and both forbidden Robinhood execution calls in the broker package.
The corrected checks also accept a recursive safe DTO and the existing
Webhook.send retry pattern. Recursive field inspection adds three
handleShadow candidates at server.go lines 207, 215 and 218 for embedded
PlanPerformance values. The total_pnl_usd exception remains narrow.

The owner moved the test package to `test/archcheck` after the original
location added a test-only island. The four Go files moved unchanged.
The graph still counts test-only packages in internal and pkg. Both
trees reached 29 of 47 packages with the same 18 islands and no new
islands. Neither the canonical manifest nor the diff guard changed.

The command above passed in 745 ms of package time on the first run.
Three uncached repeats took 560, 479 and 466 ms of package time
(1.12, 0.96 and 0.96 seconds end to end). Peak command RSS across
these runs was 105,872 KiB. The 400 ms target remains unmet. Identical
source trees already share a single parse and analysis. Focused race
tests, vet and lint passed.
