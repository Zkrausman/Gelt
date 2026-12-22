---
ticket: FLEET-579
title: Test-only architecture checks
scope: Tier 1 offline verification
activation: false
status: blocked
---

# Architecture checks

Run from the Linux repository root with full Git history and a local
`origin/master` reference. Add `-v` for individual findings and counts.

```sh
GOFLAGS=-buildvcs=false GOTMPDIR=$HOME/.cache/gotmp GOMAXPROCS=2 \
  go test -p 2 -count=1 ./internal/archcheck/...
```

## Files and behavior

- `internal/archcheck/graph_test.go` reads the current tree and a local Git
  archive of the merge base. Actions PR merges use both parents. Actions push
  builds use the event's previous commit. Missing history fails the check.
  The graph uses Linux build constraints and both optional command tags,
  counts test-only packages and traverses production imports from the eight
  command roots. A new island includes an old package losing its last edge.
  The existing `testdata/wiring_debt.txt` is read-only. At most three unique
  current islands may be documented with a FLEET ticket and an exclusive
  UTC expiry. No row authorizes an island.
- `internal/archcheck/rules_test.go` parses production declarations under
  cmd, internal and pkg. It resolves local types, traces float-derived
  expressions into monetary sinks, checks wire fields, scales, rational
  strings and conversion errors, and locks runtime imports and execution
  entry points. All server Go files, including Cobalt variants, are scanned.
  The dashboard exception covers the existing handleShadow total_pnl_usd
  field and conversion only.
- `internal/archcheck/retry_test.go` checks direct mutating request loops
  against bounded attempts, a context deadline, an immutable pre-loop key
  and a Retry-After delay with cancellation.
- `internal/archcheck/fixtures_test.go` exercises isolated Go snippets and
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

The focused fixture tests passed in 0.050 s and focused lint reported zero
issues. The full focused command exited 1 in 0.792 s of package time.
G reached 29 of 48 packages and rejected the sole new island,
`gelt/internal/archcheck`, which is test-only. The canonical manifest
remains unchanged. A separate compiled test run measured 0.55 s wall
time and 90,664 KiB peak RSS with GNU time. The 400 ms target was missed.
