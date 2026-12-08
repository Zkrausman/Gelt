---
type: implementation-specification
title: M32 Local Analytical Options Desk
ticket: M32
status: implemented
timestamp: 2026-12-08T00:00:00Z
---

# M32: Local Analytical Options Desk

## Scope

Add a responsive, dark-mode V2 workspace route that reads explicitly selected M29 enriched-chain, M30 hypothetical-spread, and M31 observation-journal JSON files in the browser. The view is local-first and descriptive. It does not contact a provider, request credentials, submit orders, select strategies, make trading decisions, or describe supplied journal status as current runtime health.

## Behavior

- Each report is read from a user-selected local file with a strict size limit, UTF-8 decoding, duplicate-key rejection, bounded JSON parsing, and schema/value validation.
- RFC3339 timestamps require valid calendar dates; quote freshness compares nanosecond precision against the report’s supplied age bound.
- M29 marks, flags, IV and Greeks remain as supplied. Missing values stay unavailable. Selectors filter the IV/Greek chart by measure, expiration, and option type.
- M30 structure details show reported quote/model coverage, net model value, max loss, and descriptive risk coverage. The terminal payoff curve is recomputed only when quote and model coverage are complete, every leg has a supported OCC contract symbol with available model status, and the M29 quote is cross-checked against its preserved input snapshot (bid, ask, positive sizes, timestamp, flags, midpoint, and freshness age) as well as the M30 leg values.
- M31 entries show recorded time, source kind, hash prefix, and caller-supplied risk/circuit-breaker statuses. The view does not validate cryptographic hashes or elevate them into present status.
- Parsing and control-update durations are measured using `performance.now()` in the current browser session and disclosed as device/report-size dependent.
- The interface is keyboard-focusable, tabular-numeric, and responsive at narrow widths; charts are local SVG with no third-party plotting dependency.

## Limits

- M29: 8 MiB and 2,000 contracts.
- M30: 16 MiB, 50 structures, and 200 total legs.
- M31: 8 MiB and 4,096 observations.
- Values are presented in source quote units; this display does not add currency or underlying metadata absent from the reports.

## Changed files

- `v2/web/app/options-desk/page.tsx`
- `v2/web/components/OptionsDesk.tsx`
- `v2/web/components/OptionsDesk.module.css`
- `v2/web/lib/options-desk.ts`
- `v2/web/lib/options-desk.test.ts`
- `v2/web/components/WorkspaceNavigation.tsx`
- `v2/web/lib/workspace-navigation.test.ts`
- `v2/IMPORT-MANIFEST.json`
- `docs/specs/M32-options-desk.md`

## Verification

Local verification: focused V2 tests passed (18/18), TypeScript compile passed, and the V2 web production build passed. Pinned Playwright CLI 0.1.25 accepted Go-generated M29/M30/M31 files on desktop and 390×844 mobile; no external report requests occurred. Local browser measurements: M29 2,557 bytes parsed in 2.2 ms; M30 9,347 bytes parsed in 2.3 ms; M31 journal 11,136 bytes parsed in 2.8 ms. A metric-selection interaction measured 4.1 ms. These are one-session observations, not performance guarantees.

The first exact-head CI attempt exposed V2 import-integrity accounting: the desk navigation and new files were missing current entries in `v2/IMPORT-MANIFEST.json`, and a homepage link changed a checksum-pinned file. The homepage link was removed; the route remains discoverable in shared workspace navigation. Manifest hashes and added-file entries now cover the M32 route, UI, tests, and navigation. `node scripts/verify-import.mjs` passes (82 upstream paths, 604 candidate files), as do the focused desk/navigation tests (18/18). PR #171 merged as `955016bc24a990db2c8550bac9e3d98b8e5d2d58`; exact-head and exact-master CI passed on that commit, including `Gelt CI` and `V2 offline foundation`.

Root `go test ./...`, `go test -race ./...`, `go vet ./...`, `go build ./...`, and three 3-second parser/status fuzz runs passed. Local full V2 `npm test` did not pass (440 failures/26 files; durable ledger, observed evidence, and provisioning unavailable); the V2 smoke check likewise failed at observed snapshot receipt initialization. The host has Node 24.21.0 while repository CI uses Node 22, and no Node 22 installation was present. `npm run lint -w web` entered Next's interactive first-time ESLint setup and exited; no lint configuration was changed. Pinned golangci-lint v2.15.0 reported 141 existing findings across unchanged Go files. Pinned govulncheck v1.10.0 reported Go standard library issues because local Go is 1.26.8; repository CI uses Go 1.26.11. These repository-wide local toolchain/backlog results do not originate in M32 files; exact-head CI and review remain required before merge.

Independent and adversarial reviews found and closed payoff coverage and source-quote validation blockers, with regression tests. Final reviews found no blocker/high findings. M32 follow-up fixes now compare preserved quote timestamps at nanosecond precision, reject flagged M30 legs from payoff, and add each explicit leg strike to the sorted chart grid while retaining regular samples; numerically coincident base samples snap to the strike so the chart has no duplicate sample. Successfully loading a replacement M30 report and clearing the report both reset structure selection to index zero.

Follow-up verification: the focused options-desk tests pass (6/6), including regressions for a narrow iron condor, one-nanosecond quote mismatch, M30 leg flags, and payoff sampling at explicit strikes. `npm run build` and `node v2/scripts/verify-import.mjs` pass. The pinned Playwright 0.1.25 CLI and 1.56.1 test dependencies accepted the generated M33 synthetic fixture set in the actual production desk; the acceptance selected structure 4, loaded a one-structure replacement, and verified selection reset to 0. The same run checked desktop and 390×844 mobile layouts and observed only local requests. One final-code capture measured M29/M30/M31 parsing at 4.2/5.3/7.4 ms and control update at 6.8 ms; timings vary by device and report size. Screenshots were inspected from `/tmp/m32-chart-selection-screens` and are not shipped as repo artifacts. `go test ./...`, `go test -race ./...`, `go build ./...`, and `go vet ./...` pass; pinned golangci-lint v2.15.0 reports zero new findings against `origin/master`. Pinned govulncheck v1.10.0 exits 3 locally because Go 1.26.8 has 12 reachable standard-library findings fixed in Go 1.26.11; the branch CI toolchain remains Go 1.26.11. Exact-source CI remains the delivery gate.

M33 adds a generated-fixture browser acceptance for this desk; its result belongs to the M33 exact-source CI receipt.
