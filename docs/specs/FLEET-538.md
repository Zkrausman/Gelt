---
ticket: FLEET-538
title: Terminal Cobalt read-only operations console
scope: offline
---

# Terminal Cobalt v2

Run from the checkout root with Go 1.26.12. Start empty with
`go run pkg/server/cobalt_v2_cmd.go` and open <http://127.0.0.1:8086/>.
All paths are optional startup flags. For example, with saved exports:

```sh
go run pkg/server/cobalt_v2_cmd.go -port 8086 \
  -fleet fleet.export.json -lifecycle snapshot.json \
  -funnel research_funnel.json -audit alerts.jsonl \
  -observer observer.json -benchmark leaderboard.json
```

Use `-fleet fleet.forward.json` for a forward snapshot. The mode badge
describes the exporter. The console never connects to a feed or broker.
The separate loopback listener exposes only GET on `/`, `/api/state` and
`/events`. It leaves the legacy telemetry mux, authentication defaults and
all control paths alone. Keep this unauthenticated view local.

## Reading the panels

- Shadow Fleet shows the last reported equity, drawdown and native legs.
  Neither #348 schema contains a series. A refresh replaces a snapshot and
  never adds a history point.
- Lifecycle shows the snapshot's own mode, Tier 3 lock, allocations, cash
  reserve and chronological receipts. Weights plus cash must sum to one.
- Historical charts, Pearson correlations and regime slices use the optional
  Cobalt benchmark leaderboard. They describe the historical benchmark only.
  Missing series, insufficient returns and zero variance cannot establish
  correlation.
- The research funnel shows current stage counts, duplicates, blockers and
  reported paid LLM cost. A missing report cannot establish zero spend.
- Health uses the saved observer clock and gaps. The alert list reads at most
  25 recent router records from a bounded suffix.

Inputs remain exact. The server converts rational metrics to fixed base-10
values with `money.NewWireDecimal` for display. A missing, malformed or
oversized snapshot (over 16 MiB) leaves its panel unavailable without
reporting the path or raw input. SSE sends a change hash at most once every
two seconds with up to 16 clients. Browsers can fall back to polling.

## Files and verification

- `pkg/server/cobalt.html` embeds the five panels, renderer and refresh logic.
- `pkg/server/cobalt_v2_cmd.go` is the named-file entry point.
  `cobalt_v2.go` owns routes, reads and SSE. `cobalt_v2_sources.go` projects
  the exports. `cobalt_v2_history.go` matches both ends of each return
  interval and limits the matrix to 2–32 scored series.
- `pkg/server/cobalt_v2_test.go`, `pkg/server/testdata/ops/` and
  `pkg/server/testdata/cobalt_v2.cjs` cover the HTTP, data and DOM contracts.

The synthetic replay came from `cmd/gelt-shadow-fleet` with 158 daily bars
per asset, the default five manifests and rising BTC/ETH prices. The offline
`cmd/gelt-lifecycle` example policy and synthetic qualifying evidence produced
the corresponding snapshot and router audit. The forward gap fixture is the
one already shipped by shadowfleet. The funnel matches the JSON emitted by
FLEET-537 `research.corpus export-funnel` at `f00b4ef` for eight synthetic
papers. No private reports or live services were used.

Reproduce from the checkout root with the pinned browser package installed:

```sh
export TMPDIR=$(mktemp -d "$HOME/.cache/gotmp/cobalt.XXXXXXXX")
go test -p 2 ./pkg/server/...
go build -o "$TMPDIR/cobalt" pkg/server/cobalt_v2_cmd.go
node pkg/server/testdata/cobalt_v2.cjs "$TMPDIR/cobalt"
```

Focused server tests passed, including cancellation, stream capacity and
a same-mtime content change. Chrome passed empty and populated checks at
1440 and 390 pixels, including the change from replay to forward via SSE
and polling. The checks observed only loopback GETs and no console warnings,
errors or document overflow. These checks cover synthetic exports only.
