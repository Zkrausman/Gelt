---
ticket: FLEET-675
base: ccef59ddfda355ea10223a8a5e9e325610c1e093
scope: offline Forward receipt validation
status: draft
---

# Validate each new receipt once per Forward reconstruction

The diagnostic at `2153210` measured 1.065509893 s including restart
in a profiled non-race run. Three race runs timed out at 5.11, 5.02
and 5.10 s. Preview and commit each decoded 1, 3, …, 61 prior receipts
on the paired ticks. That is 1,922 strict receipt decodes per 31 ticks,
repeated on restart.

## Files and invariants

- `internal/wiring/forward.go` owns one zero-value lifecycle history in
  each private Forward session. SQLite integrity, checkpoint replay,
  exact row matching, export comparison and the outer flock are unchanged.
  Every invocation starts cold, including committed retries.
- `internal/router/router.go` passes the history to preview. The router
  still sees every committed receipt and evaluates the fresh transition
  before commit. Ledger recovery, risk-reducing exits, the owner BTC
  floor and Tier 3 restrictions are unchanged.
- `internal/lifecycle/decision.go` and `internal/lifecycle/run.go` keep
  separate shared and exclusive file locks. Each call rereads the journal
  and verifies the binding, policy digest and checkpoint hash. Preview
  still requires a complete checkpoint. Run still accepts a valid synced
  suffix after an interrupted rename. No change to write or sync order.
- A reuse hit requires replay mode, the same directory and binding, and
  byte equality over the entire previously validated prefix. Its last
  byte is a complete record boundary. The original decoder and chain
  checks resume with all prior keys, sequences and per-strategy receipts.
  A changed prefix takes the full validation path after checkpoint checks.
  A failed extension clears all partial indexes. Evaluation uses detached
  rows, metric maps and indexes. Neither generated receipts nor mutable
  checkpoint state enter the cache.
- On this append-only path the 31 paired ticks strictly decode 61 prior
  receipts in total. The last generated pair is outside the next read.
  File reads, hashing, comparisons, copying and router history scans still
  scale with prefix size per tick. Only repeated structural decoding and
  validation are eliminated.
- `internal/lifecycle/replay_history_test.go` compares cold and warm
  previews and durable bytes through promotion, retries and demotion.
  It mutates returned state, tests lock contention, policy drift, truncation,
  reordered and malformed records even under recomputed pins, a torn
  suffix and exactly-once recovery followed by a cold preview.

## Verification

Go 1.26.12, GOMAXPROCS=2, -p 2, -buildvcs=false, disk GOTMPDIR,
GOPROXY=off and the shared heavy-test lock. Synthetic fixtures only.
The spine test and its five-second deadline are unchanged.

| Check on ccef59d plus this patch | Result |
| --- | --- |
| go test -v -count=1 ./test/shadow_e2e/... | PASS, spine 653.468793 ms and 757.949278 ms on repeat |
| go test -v -race -count=3 ./test/shadow_e2e/... | PASS, spine 2.899671760 / 3.327314767 / 3.338106691 s |
| Same race package repeated | PASS, spine 4.317067310 / 3.992677356 / 3.348217668 s |
| go test -v -race ./internal/wiring/... ./internal/lifecycle/... ./internal/router/... ./test/archcheck/... | PASS including Rule L, zero unclassified, current=[] and new=[] inversions, 47/56 reached, nine existing islands and zero new |
| golangci-lint run --new-from-rev=ccef59ddfda355ea10223a8a5e9e325610c1e093 | PASS, zero issues |
| go vet ./..., go build ./..., govulncheck ./... | PASS, no vulnerabilities reported |
| Remaining packages from go list ./..., normal and -race | PASS in both partitions |

**Timing limit.** The requested sub-500 ms result was not reproduced
on the final base. Five profiled runs took 651–935 ms each. Of 2.12 s
sampled CPU in 3.73 s elapsed, 0.14 s was in ReplayHistory.restore,
including 0.09 s in strict chain extension. Even eliminating that
remaining work would save only 28 ms of sampled CPU per run on average.
The measurements do not establish a universal wall-clock bound.

**Environment.** Initial work on ec81971 was interrupted. A fresh clone
of green ccef59d received the identical five-file Go patch. With disk
GOTMPDIR and system TMPDIR, unrelated child-process fixture guards rejected
mismatched temp roots. Matching both to disk fixed those guards but the
shadow package's TestResearchHandoff timed out at 9.29 s. The monolithic
race command exited 143 before completion. Both modes were therefore
verified in two partitions, matching disk roots for every other package
and retaining the intended system temporary journal for shadow_e2e.
No package or assertion was removed. No live access or activation.
