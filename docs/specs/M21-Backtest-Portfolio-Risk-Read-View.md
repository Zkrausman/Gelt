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

Both reports are bounded to 1 MiB and validated for exact fields, duplicate JSON
keys, finite values, metric consistency, coverage, and M20 limit-state
consistency. Invalid files replace the previous display with a fixed error
state; clearing a report removes it from the page state.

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

Independent functional and adversarial reviews, exact-head hosted CI, and
mergeability are PR delivery gates and will be recorded in the final delivery
report after they complete.
