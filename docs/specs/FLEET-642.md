---
ticket: FLEET-642
base: 848e79453d3a4da857483292a9bd30688e1d979b
scope: Terminal Cobalt read-only replay display
tier3_locked: true
activation: false
owner_pixel_review: pending
---

# Strategy lifecycle in Terminal Cobalt

The existing `-op serve-cobalt` route reads the operator-selected
`-lifecycle` snapshot from [FLEET-633](FLEET-633.md). No new source,
auth path, user action, service, provider or broker is involved.

- `pkg/server/cobalt_v2_sources.go` attaches the projection to the existing
  validated allocation view in `/api/state`. The same event stream and
  polling fallback refresh it.
- `pkg/server/cobalt_loop.go` accepts locked v2 replay snapshots. It counts
  current stages, including strategies currently at qualified. Counts are
  neither cumulative throughput nor historical paper counts. Corpus
  research stays in its separate panel. The export has no tested-hypothesis
  total or matched simulated and actual Paper fills. Both stay unavailable.
- The latest committed receipt metrics supply days, trades, drift, CUSUM loss,
  fast up/down and clean bars. A same-bar retry can advance the snapshot
  clock. The UI then labels the original receipt time. Drift is the replay realized-minus-modeled
  slippage in bps. Exact decimal inputs become four-place WireDecimal
  strings. Missing or malformed readings remain unavailable. A demotion
  reason requires a visible allocated-to-demoted transition in the
  current spell. The snapshot contains at most 20 receipts. A truncated
  trigger, missing metric or manual safety request cannot prove a cause.
- `pkg/server/cobalt.html` renders the replay timestamp, current stages
  and strategy rows using text nodes. The reference meter uses the lesser
  fraction of seven days and 15 trades, capped at one. The 7–14 day range
  is guidance only. The panel makes no promotion decisions.
- `pkg/server/cobalt_loop_test.go` covers invented exports, all four
  triggers, cooldown, unavailable evidence, exact display and method
  rejection. The existing operator TestCobaltReadOnly verifies the
  GET/HEAD wrapper, bodyless HEAD and mutation refusal.
- `docs/specs/FLEET-642.md` records limits and verification.

## Verification

With the shared heavy-test lock, Go 1.26.12, GOMAXPROCS=2, GOPROXY=off,
GOFLAGS=-buildvcs=false and disk GOTMPDIR, the following passed.

```sh
go test -p 2 -race -count=1 -v ./pkg/server/... ./cmd/gelt-shadow-fleet/... ./test/archcheck
go vet -p 2 ./...
golangci-lint run --new-from-rev=848e79453d3a4da857483292a9bd30688e1d979b
```

The race suite took 22.764 seconds. Cached offline govulncheck passed.
Architecture M1, M2, W and 17 were zero, L was one and new islands were zero.

## Visual check

Built the real CLI and ran it only on temporary 127.0.0.1 ephemeral
listeners with the journal variable unset. One invocation used an invented
snapshot and another had no files. Playwright CLI 0.1.25 in Chrome captured
the following temporary files under `/tmp/fleet642.J7Rd5iwO/`.

| State | Desktop | Mobile |
|---|---|---|
| Synthetic | populated-1366x768.png | populated-390x844.png |
| No export | unavailable-1366x768.png | unavailable-390x844.png |

Local visual inspection passed at both sizes. The full panel fit,
including the trigger, cooldown and missing-fill explanation. Document
width equaled viewport width. Requests were loopback GETs to /, /api/state
and /events only. Zero console warnings or errors. Browser and servers
were closed. Hold the draft for Herbert and Zack's separate pixel review.
