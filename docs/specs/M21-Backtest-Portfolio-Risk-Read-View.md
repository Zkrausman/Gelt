---
type: specification
title: M21 Backtest and Portfolio Greeks/Risk read-only view
status: implemented
---

## Outcome and authority

M21 adds a responsive `/backtest-risk` page that reads only local files selected
by the user. It displays M19 `backtest.Result` JSON and M20
`gelt risk-report` output without recomputing either report. It performs no
account, market-data, strategy, recommendation, guardrail, or execution work.
No report is bundled or loaded by default. File bytes are parsed in the browser
tab and are not sent to a server.

## Accepted records and provenance

The M19 input uses the exact exported `Result` field names. Win rate is shown
as a percentage because M19 records 0–100; profit factor is a ratio;
drawdown is shown as a percentage against M19's fixed synthetic starting
balance of 10,000 price-times-quantity units; and net P&L is shown in
price-times-quantity units because `Result` does not record currency. The UI
distinguishes M19's synthetic drawdown basis from M20's supplied-equity
drawdown. A null profit factor is displayed as unavailable. The UI names only
the local selected file and explicitly says that M19 has no source, symbol,
strategy, or period provenance.

The M20 input is the strict JSON output from `gelt risk-report`. It must retain
`data_basis: caller_supplied_unverified`, metric coverage, missing item names,
and all four limit evaluations. Exposure and option-value units are USD;
drawdown is percent of caller-supplied equity; Greek values retain the caller's
per-share convention and time units after quantity/multiplier scaling. Missing
values remain unavailable and show their coverage. Limit labels are descriptive
only and never enable or disable another action.

M19 files remain bounded to 1 MiB. M20 reports are bounded to 16 MiB so a
valid risk-report output for up to 1,000 positions with 128-byte IDs can retain
repeated missing IDs in every coverage section, including JSON-escaped IDs.
Both reports are validated for exact fields, duplicate JSON keys, finite
values, metric consistency, coverage, and M20 limit-state consistency. Invalid
files replace the previous display with a fixed error state; clearing a report
removes it from the page state.

## Responsive behavior and non-goals

The two report cards display side by side on desktop and stack on narrow
screens; inputs, metric cards, and limit summaries stay within the viewport.
The page adds no dependency, API route, browser storage, polling, or telemetry.
It contains no fabricated telemetry, default values, strategy suggestions,
trading decisions, account connections, or order controls.

## Changed files

- `v2/web/app/backtest-risk/page.tsx`
- `v2/web/components/BacktestRiskView.tsx`
- `v2/web/lib/backtest-risk.ts` and `backtest-risk.test.ts`
- `v2/web/app/page.tsx`, `v2/web/components/WorkspaceNavigation.tsx`, and
  `v2/web/app/globals.css`
- `v2/IMPORT-MANIFEST.json`
- `tests/research-browser/backtest-risk.mjs` and its README
- `.github/workflows/v2.yml`
- `docs/specs/M21-Backtest-Portfolio-Risk-Read-View.md`

The V2 import manifest now records the already tracked `v2/AGENTS.md` as a
local governance file and accounts for the M21 additions and updated hashes.
The guardrail file itself and upstream source hashes remain unchanged.

## Verification evidence

Local verification on the completed M21 candidate before the review clarification:

- Go 1.26.1: `go build ./...`, `go test -race ./...`, `go vet ./...`, and
  `git diff --check` passed.
- V2: server tests passed (18); worker/web Vitest passed (112 files, 2,233
  tests; one file and 28 tests skipped by the Linux-only configuration); V2
  script tests passed (59); `npm run test:smoke`, production build, and
  `node scripts/verify-import.mjs` passed. The build prerendered `/backtest-risk`.
- M21 Playwright acceptance passed on Linux Chromium with sandbox enabled. It
  exercised explicit local M19/M20 files, provenance, units, unavailable and
  missing-data states, informational limit comparisons, clear/error handling,
  desktop/mobile viewport overflow, and rejection of external/API requests.
- Scientific reference verification used CPython 3.12.14 and locked uv 0.12.19:
  97 tests passed; the local MCP replay completed all 18 comparisons and wrote
  evidence SHA-256
  `508bfd74fdde3644fe406cd4d59e0badaaa63a16a770dc9baf43219138ef4412`.
- `v2/IMPORT-MANIFEST.json` now explicitly records the already tracked local
  `v2/AGENTS.md` governance file; its contents and upstream entries were not
  changed. The import verifier passed with the corrected inventory.

After the review clarification made the synthetic M19 drawdown basis explicit,
the targeted parser/navigation tests passed again (36/36), the import verifier
passed, the production build passed, the M21 browser acceptance passed with an
assertion for that caveat, and `git diff --check` passed. The clarification did
not change Go or scientific sources.

Round 1 synthetic-output audit follow-up:

- The original 1 MiB M20 default rejected a larger report; an 8 MiB cap also
  remained too small for the 8,953,958-byte regression report. After the 16 MiB
  limit change, the focused parser suite passed (24/24). A synthetic
  `gelt risk-report` CLI run with 1,000 positions emitted 9,087,125 bytes from
  a 206,015-byte input; the existing M20 parser accepted those exact
  Go-produced bytes after the change. Synthetic Go
  `backtest.Result` (119 bytes), expiration payoff (166 bytes), structure
  analysis (363 bytes), and stress report (10,343 bytes, 12 scenarios) outputs
  were also accepted by their existing view parsers.
- On Go 1.26.8 and Node 24.21.0, one full V2 test command completed server
  tests (18/18), Vitest (113 files, 2,253 tests; one file and 28 tests skipped),
  and Node script tests (59/59); its final import check found in-checkout Node
  runtime caches and exited with an error. With Node's compile cache directed
  to `/tmp`, the import verifier passed (82 upstream paths, 594 candidate
  files). A repeated full Vitest run had two timeout failures in existing
  integration tests; both affected files passed when rerun in isolation
  (95/95). The production build, smoke gate, and focused M20 parser tests passed.
- The local M21 browser acceptance was not run because its pinned Playwright
  test package is absent. Its first hosted attempt exposed stale browser-test
  selectors that still expected the former 1 MiB M20 label. After updating
  both M20 selectors to 16 MiB, hosted V2 workflow run 164 passed the M21
  responsive browser acceptance and retained its screenshots.
  Local `go build ./...` emitted four `error obtaining VCS status` failures
  (exit status 128). Both `go test ./...` and `go test -race ./...` had one
  failing `cmd/gelt/TestDegradedTelemetryPresentation` test; its nested CLI
  fixture build hit the same VCS error, while the other packages passed.
  `go vet ./...` passed. No Go or scientific calculation source changed.

On code head `b1b1af2`, hosted Gelt CI run 356 and V2 offline foundation run
164 passed. This included the Go build, race-enabled tests, bounded numerical
fuzz targets and vet, Node 22 tests/build/smoke, scientific-reference checks,
and the M21 responsive browser gate. The PR branch later merged the newly
advanced M31 base with a normal merge commit; exact-head CI is being rerun on
that merged source.

Independent functional and adversarial reviews, exact-head hosted CI, and
mergeability are PR delivery gates and will be recorded in the final delivery
report after they complete.
