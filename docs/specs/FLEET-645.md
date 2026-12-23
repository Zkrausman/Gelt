---
ticket: FLEET-645
base: 90ed484acb9b686429cc94b00cc93f71de510af9
scope: read-only factory aggregates in Terminal Cobalt
activation: false
tier3_locked: true
owner_pixel_review: pending
---

# Factory screening evidence

`pkg/server/cobalt_v2_sources.go` reads only the fixed names
`ledger.jsonl` and `missing_primitives.jsonl` under an explicitly configured
absolute `GELT_COBALT_FACTORY_DIR`. There is no default directory or request
override. Each regular file is limited to 1 MiB. Both must exist, even
though the producer may omit the receipt file when no primitives are
missing. An empty receipt file matches only a ledger with no gaps.

For a valid locked replay, GET `/api/state` includes a nullable
`Lifecycle.Loop.Factory` object. Without a replay the loop remains unavailable.
The operator's existing GET and bodyless HEAD wrapper rejects mutations.
An unavailable source leaves other panels intact. A new request picks up
changes. Factory files alone do not trigger the existing SSE fingerprint.

`pkg/server/cobalt_loop.go` checks up to 256 complete factory.v1
REGISTER/RESULT pairs. It checks canonical lines and SHA-256 links,
registration identity, holdout and projection pins, candidate packet and
family hashes, result identities, counts and corresponding receipt bytes.
It never opens referenced objects or evaluates strategy rules. The chain
provides local consistency evidence only. It cannot authenticate a replaced
history or establish the validity of the underlying market data.

- `Screened` counts retrospective Train + Validation candidate scores across
  completed batches. A repeated test in another batch counts again.
- `Refused` counts proposals requiring missing primitives and supported
  candidates in NOT_SCORED results. Extra corpus gaps are not proposals.
- `MissingPrimitiveIDs` counts distinct primitive names across receipts.
  No names, citations, proposals, paths, reasons or row hashes are returned.
- The factory emits no qualifications. The current Qualified stage still
  comes exclusively from the locked replay snapshot.

`pkg/server/cobalt_loop_test.go` uses the committed Python factory with
invented temporary projections, proposals and a deliberately missing
object. It checks aggregate JSON, mutation refusal, privacy, unscored
results, inconsistent rehashed rows, corruption and file boundaries.

The only edit to `pkg/server/cobalt.html` binds Hypotheses tested to
`view?.Factory?.Screened`. The existing fallback displays UNAVAILABLE.
The existing footer still mentions missing test totals. Its wording is
outside the approved single binding. No markup or styling changed.

## Offline evidence

Go 1.26.12 TestCobaltFactory passed. Across two synthetic batches it
observed 2 screened, 4 refused and 2 distinct missing IDs alongside one
qualified replay strategy. The 17 factory Python tests passed.

Playwright CLI 0.1.25 in Chrome rendered the console's in-process GET
responses with an intercepted loopback event stream. No listener was
started. With the same invented replay, the first cell showed 2 with a
single synthetic batch and UNAVAILABLE without the source. Document width
matched the viewport at 1366×768 and 390×844. All requests were intercepted
loopback GETs to /, /api/state and /events. No console warnings or errors.
The four PNGs stay outside Git for independent pixel review.
