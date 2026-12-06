---
type: Specification
title: M16 offline fictional option-chain view
timestamp: 2026-12-06T00:00:00Z
status: implementation-candidate
execution_enabled: false
---

## Scope and behavior

`/options-fixture` is a public standalone educational support view linked from
the existing focused workspace's Supporting records. Its fixed local rows use
fictional example identifiers, invented units and no instrument, market, account,
provider or order data. No new protected capability, account context, API route,
fetch, storage, execution or promotion path is added. The primary three-step
workspace and shared navigation are unchanged.

The view uses native semantic HTML table, row/column headers, caption and a
keyboard-focusable horizontal scroll region with a visible instruction; a sticky
identity column preserves row context. Status distinguishes populated, valid
empty and malformed fixtures. Invalid input fails closed without partial rows;
`N/A` means absent, never zero. The counts summarize supplied fictional rows only.

## Dependency fit and provenance

Brain R5 `knowledge/wiki/chart-options-library-shortlist.md` reports its dated
December 6 evidence: Lightweight Charts v5.3.0 (Apache-2.0, README/NOTICE
attribution requirements) provides a numeric `createOptionsChart` axis; it is
not necessary for this four-row semantic display. TanStack Table is a headless
table toolkit (MIT); the observed v9.3.2 release in that reference was for Vue
devtools, not a verified React adapter release. Neither is adopted, installed,
imported or represented as a current license/version re-verification. Native
React/HTML/CSS meets the bounded requirement without either dependency or new
attribution obligations. The production and test dependency lockfiles, package
manifests, retained resolutions and existing notices remain byte-identical.
The existing separate Playwright 1.56.1 test-only package is reused, not imported
by production. V2 inventory hashes account for all added and modified paths.

## Changed files

- `v2/web/app/options-fixture/page.tsx`, `v2/web/components/FictionalOptionsView.tsx`
- `v2/web/lib/fictional-options.ts`, `v2/web/lib/fictional-options.test.ts`
- `v2/web/app/page.tsx`, `v2/web/app/globals.css`, `v2/IMPORT-MANIFEST.json`
- `tests/research-browser/options-fixture.mjs`, `.github/workflows/v2.yml`
- This specification.

The browser acceptance runs actual built Next on isolated loopback, sandboxed
Chromium and disposable environment, checks semantic table roles, fixed zero and
missing observations, desktop and narrow layouts, scrolling and keyboard
selection, empty/malformed states, restoration, and rejects nonlocal or API page
requests. The hosted gate retains screenshots independently of other existing
protected-browser gates.

## Candidate verification

Linux: Go 1.26.1 build, vet and `go test -race ./...` passed. Node 22.23.5
with npm 10.9.4 installed the retained V2 lock. Full `npm --prefix v2 test`
passed with private ext4 TMPDIR and `VITEST_MAX_FORKS=2 VITEST_MIN_FORKS=2`:
server 18 passed, worker/web 2196 passed and 28 retained conditional skips,
script tests 59 passed; import inventory 581 files verified. Initial default
/tmp run failed existing ledger storage tests (tmpfs not allowed); an
intermediate concurrent ext4 run timed out four existing integration tests.
The isolated two-fork rerun passed without changing storage guards or test
limits. V2 production build and offline smoke succeeded. Python 3.12.14 local
scientific verification: 97 tests passed and 18 reference replay checks passed
(evidence SHA-256 `4d2759cec13e78ca475477991ecffad0f483ef704aa589b935b417d82bb24f90`).

Built Next 15.5.25 browser acceptance locally passed using Chrome
158.0.8127.107, Playwright 1.56.1, sandbox enabled, 1280×800 and 375×812
viewports. All five screenshots below were captured and visually inspected;
no document overflow and the narrow scrolled identity/bid/ask headers did not
overlap. Empty/malformed cases removed all table rows; keyboard selection and
restoration passed. No external or API page requests were observed.

| Local synthetic browser capture | SHA-256 |
| --- | --- |
| desktop.png | `e9cf04daaf7ab2bdcd802185943dce1c9c7c3b54a2026da7ad697ea2b081ef8f` |
| narrow.png | `6e7f3c1050c4a8b8de1942a43fe327e56df8ecaa6328a069e7d23f42f07ca574` |
| narrow-scrolled.png | `13ad16aa7c90e21b392a9e012a91ce33e52afb9b71621d584ee420ea1af2caff` |
| empty.png | `ba86d937d4210d788b1649a0bdb27aa47b55c5cfaed2500625bcfebc153fba11` |
| malformed.png | `0c4d07e9e4c5996bd89fc40cc706668ef87a266f5ee1c956de76cd45a6478cd8` |

Screenshots are candidate evidence, not release approval. Existing hosted
protected-browser and package/scientific delivery gates remain unchanged and
must run on the final reviewed PR source before delivery.
