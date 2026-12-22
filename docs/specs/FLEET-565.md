---
ticket: FLEET-565
title: Terminal Cobalt strategy diagnostics
scope: read-only reports
activation: false
---

# Terminal Cobalt strategy diagnostics

## Scope

- `pkg/server/cobalt_v2.go` and `pkg/server/cobalt_v2_cmd.go` add the strategy route and optional startup diagnostics path to the separate Cobalt console.
- `pkg/server/cobalt_strategy.go` reads a bounded snapshot, formats exact values, bins trade results and prepares the ZIP in memory.
- `pkg/server/cobalt.html` links fleet cards to strategy pages and filters strategies or fills when the user presses `/` and types.
- `pkg/server/cobalt_strategy_test.go` and `pkg/server/cobalt_pixels_test.go` exercise synthetic reports and the browser.
- `docs/specs/FLEET-565.md` records the data contract and checks.

The existing console remains GET-only with no auth or control routes. Its standalone command binds to loopback. There are no changes to the primary server, runtime or report producers. Keep the console private. All pages show saved snapshots and cannot establish current broker state.

## Inputs

`GET /strategies/{id}` looks up the strategy in the existing startup fleet file. Missing, unknown and invalid IDs return 404. IDs are single path segments up to 128 bytes. No URL selects a file. The detail page is a point-in-time read. Reload it to refresh.

Native fleet terminal snapshots do not include execution history or individual grid cells. An optional `-diagnostics` file (`CobaltFiles.Diagnostics`) supplies them. A minimal synthetic example follows.

```json
{
  "Schema": "gelt.cobalt.diagnostics.v1",
  "Mode": "replay",
  "Strategies": [{
    "strategy_id": "btc-breakout",
    "bar_ts": "2026-11-30T00:00:00Z",
    "Fills": [{
      "At": "2026-11-29T20:30:00Z", "Symbol": "BTC/USD", "Side": "sell",
      "Qty": "0.0124", "Price": "87600.25", "Fee": "3.02", "PnL": "-50/3"
    }],
    "Neighbors": [{"X": 0, "Y": 0, "Return": "5.84"}]
  }]
}
```

Use exactly the fleet source mode (`replay` or `live-forward`), strategy ID and bar instant. The exporter of the supplemental file is responsible for consistency with that snapshot. Fills use RFC 3339 instants through the snapshot, fleet symbols, buy or sell, native quantity and USD price, fee and optional realized P/L. Each supplied P/L counts once in the histogram, including zero. The USD cuts are −100, −50, −10, 0, 10, 50 and 100 with equality in the upper bin. X and Y are parameter offsets from −1 through +1, with the base in the center. Return is net percent in percentage points. No interpolation or strategy ranking is inferred.

Missing fills remain unavailable. An explicit empty array means zero recorded fills. Unreported cells and P/L are shown as dashes. Mismatched or malformed strategy details are discarded as a unit. The diagnostics file limit is 2 MiB, with up to 4,096 strategies, 1,000 fills and nine distinct cells per selected strategy. Exact numeric strings use the existing fleet parser and WireDecimal. Fill and neighbor values preserve terminating decimals beyond 18 places, including exact ratios with a terminating decimal expansion. Ratio numerators with redundant leading zeros are rejected to avoid octal interpretation. Recurring ratios round to 18 places. Wire strings exceeding 128 bytes invalidate the supplemental detail. The page trims only insignificant fractional zeros. Histogram membership uses the original exact ratios. No browser conversion of journal fractions is required.

## Download

`GET /strategies/{id}/diagnostics.zip` rereads the configured snapshot. The archive contains `strategy.json` and `fills.csv`, with fixed filenames and explicit source mode. A missing history produces JSON null and a header-only CSV. Formula-leading text is prefixed with an apostrophe, including after leading whitespace or controls. Validated signed decimal amounts retain their sign. The combined uncompressed payload and the final archive each have a 2 MiB limit. No source paths, raw audit events or original report blobs are included.

## Verification

From the repository root, use Go 1.26.12 and the repository browser package's pinned @playwright/test 1.56.1 with Chrome available. The second command opts into a temporary loopback test and saves viewport PNGs under a new temporary directory printed by the test.

```bash
GOFLAGS=-buildvcs=false GOTMPDIR=$HOME/.cache/gotmp GOMAXPROCS=2 go test -p 2 ./pkg/server/...
GOFLAGS=-buildvcs=false GOTMPDIR=$HOME/.cache/gotmp GOMAXPROCS=2 go test -p 2 -tags=cobalt_pixels -count=1 -v -run '^TestCobaltPixels$' ./pkg/server
```

Synthetic route checks cover method refusal, unknown IDs, mode and time alignment, limits, malformed numbers, positive and negative recurring values, missing detail, ZIP contents and formula protection. The browser check covers both filters, chart and grid counts, overflow, invalid numeric text, console errors and loopback-only requests at 1366×768 and 390×844. PNGs are local inspection evidence and stay outside the source tree.

Local server tests passed. Both synthetic browser sizes passed with zero console warnings or errors. Filtering for sell reduced the blotter from 38 fills to 19. Each downloaded ZIP had 38 matching REPLAY fill rows in both formats. No live data or services were used.
