---
title: "FLEET-707 — Terminal Cobalt options snapshot clock"
tier: 1
evidence: synthetic
base: 2cd8d6bcfab4d506d80cd93cde2568f9484ba5c1
---

## Operator contract

The read-only loopback console accepts an optional absolute directory in
`GELT_COBALT_OPTIONS_DIR` at construction. It never discovers a directory
from a fleet file, a neighboring report, a query, or a later environment
change. The disabled state makes no options filesystem lookup. This
change configures no service and adds no endpoint or control.

The `options` object in `GET /api/state` reports the latest collector
`utc_date`, distinct captured `roots` in SPY, QQQ, IBIT order, total
`quote_count`, and `snapshot_count` for that date. Each row contributes
once per capture. Two captures on the same date may contain the same
contract. The count describes recorded rows, not unique contracts.

| Status | Meaning |
| --- | --- |
| `current` | Latest verified date equals today's UTC date. |
| `stale` | Latest verified date precedes today UTC. The recorded fields remain visible. |
| `unavailable` | No opt-in, empty directory, unsafe or invalid input, future date, or exceeded limit. The date, roots and counts are omitted. |

The collector records a date only. The clock never ranks files by
metadata or quote timestamp. It supplies no capture instant and makes
no claim of timely, tradable quotes, liquidity, fills or replay readiness.
All states carry `feed: "indicative"`, the explicit `Indicative ≠ OPRA`
disclaimer, `tier3_locked: true`, `route: "ROUTE_SHADOW_ONLY"`, and
`options_live_unlock_usd: "$2,500.00"`. The lock is descriptive.

## Bounds and validation

Use a dedicated owner-only 0700 directory of 0600 single-link regular
files. Each lowercase SHA-256 basename with the .json suffix must match
the file bytes. The reader uses the existing descriptor walk, rejects
links and noncanonical paths, checks opened file identity, and limits
reads to 8 MiB per file, 128 MiB total and 256 files. It rejects the
whole inventory on error, so an older file cannot mask a corrupt one.

Match the collector's canonical JSON encoding, indicative feed, compact
ordered OCC symbols, 1–45 DTE window, allowed roots, decimal prices,
UTC quote timestamps and 15,064-row limit. These checks describe the
recorded inventory. Replay freshness and entry rules remain with the
options engine. No raw quote, filename, input path, secret or diagnostic
is returned through the clock.

The console serializes scans per instance. Every refresh revalidates
the inventory, identities and permissions. Only verified projections
are cached. Linux file change time invalidates cached content. SSE
includes the projected state in its fingerprint, and the existing
polling fallback reads the same API.

## Changed files

- `pkg/server/cobalt_v2.go` captures the setting and wires API and event updates.
- `pkg/server/cobalt_v2_options.go` validates and summarizes local snapshots.
- `pkg/server/cobalt.html` renders the responsive clock below the Crypto and ETF summary.
- `pkg/server/cobalt_v2_test.go` exercises startup isolation, unknown and unsafe inputs, date rollover, aggregation, malformed data, caps and refresh.
- `pkg/server/testdata/cobalt_v2.cjs` supplies private synthetic files and verifies the rendered clock, overflow, control absence and stale transitions.
- `docs/specs/FLEET-707.md` records the policy and evidence.

## Verification and completion

From the repository root with the pinned browser package installed
and a temporary output directory in `$proof`, run the Go commands under
the shared heavy-test lock.

```bash
go test -race -p 2 ./pkg/server/... ./test/archcheck/...
go build -p 2 -o "$proof/cobalt" pkg/server/cobalt_v2_cmd.go
node pkg/server/testdata/cobalt_v2.cjs "$proof/cobalt" "$proof"
```

The focused race run passed. Playwright exercised the standalone loopback
console using synthetic captures through the real options reader. The
existing barbell preview remains a separate synthetic response fixture.
Only GET requests to /, /api/state and /events were observed. No console
errors, warnings, external requests, overflow or options controls were
observed. Both SSE and polling updated the card to stale after removing
the two newest fixtures from the selected directory.

All four viewport PNGs were visually inspected. At 1366×768 the card is
one row under the portfolio. At 390×844 the date and count share a row
above the roots and policy. The entire card is visible in both states.
Populated views show 1,284 quotes across two captures and three roots.
Unavailable views show dashes, the unavailable badge and the unchanged
live lock. The images are local review artifacts outside the repository.
No production or operator data was used.

The compiled `gelt-shadow-fleet -op serve-cobalt` entry point on a
temporary loopback port returned unavailable with only a query hint and
current with the startup setting and synthetic SPY data. Linux Go 1.26.12
passed the full standard and race suites, vet, build, new-diff lint,
text govulncheck and whitespace checks. No service was reconfigured.
