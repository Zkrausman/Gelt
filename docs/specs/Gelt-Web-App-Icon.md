---
type: specification
title: Gelt Web App Mark
description: Owner-approved modern transparent PNG used unchanged as the Gelt header mark and as source artwork for the square web app install icon.
status: candidate
timestamp: 2026-12-11T07:40:11Z
---

# Gelt Web App Icon

## Purpose

Use the exact owner-approved modern option #3 as the Gelt header mark and as the source artwork for browser installation. Preserve its transparent PNG bytes, native proportions, and geometry. The header applies no crop, backing, or image optimization. The install manifest uses a separate square canvas so browsers that require square app icons can select it without changing the approved artwork.

## Delivery

- `v2/web/app/icon.png` remains the exact owner-approved transparent PNG in the Next.js app icon route. Its SHA-256 remains `2ed2dc3193cb4939fd7cbc9e2aa004adb619979e1cab9609a6d057c398d7e55f`, matching the supplied source.
- `v2/web/public/icon-square.png` is a 2048×2048 RGBA PNG with SHA-256 `db5cf17a919a8148106e7399cb27f6e96c4c60137b8f8297bc7be631d38b6d3e`. It centers the original 2048×1152 pixels between 448 transparent rows above and below; no source pixel is scaled, cropped, recolored, or masked, and decoded artwork pixels remain exactly equal.
- `v2/web/components/WorkspaceNavigation.tsx` continues using `/icon.png`. `v2/web/app/manifest.ts` points the standalone app at `/icon-square.png`, declares its 2048×2048 dimensions and `purpose: 'any'`, and declares no maskable variant.
- `v2/web/components/WorkspaceNavigation.tsx` uses the image in an accessible `Gelt home` link. The source keeps its 2048×1152 aspect ratio and is not optimized or transformed.
- `v2/web/app/globals.css` renders the mark at 72 px wide on desktop and 64 px below 600 px, with proportional height and no background or CSS color filter. The approved source colors remain unchanged across theme attributes.
- No new dependencies or trading behavior changes.

## Changed files

- `v2/web/app/icon.png`
- `v2/web/app/icon.jpg` (removed)
- `v2/web/app/manifest.ts`
- `v2/web/components/WorkspaceNavigation.tsx`
- `v2/web/app/globals.css`
- `v2/web/lib/workspace-navigation.test.ts`
- `v2/web/public/icon-square.png`
- `v2/IMPORT-MANIFEST.json`
- `docs/specs/Gelt-Web-App-Icon.md`

## Verification evidence

- The owner reference and installed PNG SHA-256 match at `2ed2dc3193cb4939fd7cbc9e2aa004adb619979e1cab9609a6d057c398d7e55f`.
- On prior refreshed code head `3c8bda6`, before the square install icon was added, `node v2/scripts/verify-import.mjs` passed (82 upstream paths and 610 candidate files), and focused Vitest passed: 19 shared-navigation tests plus 12 Paper Journal tests (31 total). Navigation assertions covered the original logo asset, responsive widths, conditional theme selector, then-current manifest route and dimensions, and absence of maskable purpose. These historical results do not validate the current install icon candidate.
- The prior head also passed the 31 focused tests, import inventory check, and `git diff --check` after its documentation-only closeout change. No claim is made here that those checks cover this candidate.
- Hosted Gelt CI #524 and V2 offline foundation #194 passed on prior refreshed code head `3c8bda6`. The current candidate still requires exact-head checks before merge.
- Fresh functional and adversarial reviews of the prior refreshed code head found no code blocker or high-severity finding. That checkpoint still had a conditional light-mode logo filter; after the current final review flagged it, the candidate removed it and added N16 to guard the no-recolor rule.
- The pre-remediation desktop/narrow-mobile visual acceptance passed as recorded below. The current CSS change removes a dormant filter and does not change the default dark presentation; final viewport verification remains pending. Native browser app-install selection is unverified, and the automated browser suite does not directly verify target-platform icon selection.
- The new canvas passed a static pixel comparison: every decoded source pixel matches at the centered offset, all 448 padding rows at the top and bottom have alpha zero, and the original source SHA-256 is unchanged. The focused manifest/icon check also confirmed the square PNG dimensions/hash, `purpose: 'any'`, and absence of a maskable entry.
- At the initial post-N15 static checkpoint, `node v2/scripts/verify-import.mjs` passed with 82 upstream paths and 611 candidate files, `git diff --check` passed, and focused Vitest N15 passed (1 test; 19 skipped) using the existing lockfile `sharp` decoder. The full-suite result for that pre-remediation candidate is recorded below; final N16/CSS changes require a post-review rerun.
- Initial independent functional and adversarial reviews of working-tree patch SHA-256 `36d090ff5e4fa55f7696c5a19a64f295e8ec6ae86fd53cd17ad71d368effac00` reported no blocker or high-severity finding. A follow-up review found a medium stale historical receipt, corrected by marking `3c8bda6` results as prior-head-only and noting, at that review time, that full Vitest had not yet run. Reviews of patch SHA-256 `b71cfd09638e75f6ad30b3d2eb4f793e645759f96a772837ff1aae3637427d4d` reported no blocker or high-severity finding and found low-severity wording ambiguity about the original PNG versus the square install canvas. The description and manifest inventory reason now distinguish the unchanged header/source image from the derived square install image. No code or image change was involved in those receipt corrections.
- The pre-remediation candidate's desktop and narrow-mobile visual inspection passed as recorded below. Native browser app-install selection remains unverified; the automated browser suite does not directly verify target-platform icon selection.
- The `sharp` decoder used by N15 resolved as existing lockfile version `0.35.4`, an optional Next.js dependency. No dependency or lockfile entry was added; exact-head CI must confirm the optional package is present in its Linux environment.

## Pre-remediation verification checkpoint (2026-12-11)

- `npm --prefix v2 run build` passed with the existing locked dependencies. Next.js compiled, lint/type-check passed, and static pages generated. The local runtime was Node `v24.21.0`.
- V2 server tests passed: 6 files, 18 tests. The complete worker/web Vitest suite passed with bounded parallelism: 116 files passed, 1 skipped; 2,282 tests passed and 28 skipped. Node script tests passed: 59/59. `node v2/scripts/verify-import.mjs` passed with 82 upstream paths and 611 candidate files. `git diff --check` passed.
- The first Vitest attempt used the host default `/tmp` (`tmpfs`), which the existing durable-storage tests intentionally reject. A focused A64 receipt test reproduced 17/18 failures on that mount and passed 18/18 with `TMPDIR=/home/zack/.cache/dev-tmp` on ext4. The complete worker/web suite then passed with that ext4 temporary directory and two Vitest workers.
- N15 pixel regression passed using the existing `sharp` package. Static checks confirmed the source hash remains `2ed2dc3193cb4939fd7cbc9e2aa004adb619979e1cab9609a6d057c398d7e55f`, the square image is 2048×2048 and `db5cf17a919a8148106e7399cb27f6e96c4c60137b8f8297bc7be631d38b6d3e`, the source rows are identical at the centered offset, and both 448-row padding bands have zero alpha.
- With the default offline runtime and pinned Playwright CLI `0.1.25`, the page loaded at `http://127.0.0.1:3000/`. The served manifest returned HTTP 200 with `display: standalone`, `/` as `start_url`, and `/icon-square.png` as its 2048×2048 `purpose: any` icon; the PNG returned HTTP 200 as `image/png` (292,954 bytes).
- Desktop screenshot: 1440×960. Mobile screenshot: 390×844; the layout wrapped its navigation and had no horizontal overflow (`scrollWidth` 390). Both screenshots were visually inspected from `/home/zack/.cache/dev-tmp/gelt-224-ui-review-2026-12-11/`.
- The browser recorded 43 successful requests, all to `127.0.0.1:3000`; there were no external requests and no console errors. It recorded 10 Next.js warnings that preloaded CSS assets were not used within a few seconds of load.
- Native Chrome install UI could not be reached: the available computer-use surfaces exposed only the in-app browser and MCP Apps, with no standalone Chrome surface. No app install, DevTools install command, or policy workaround was attempted. Native app-install acceptance remains a blocker.
- `GOTOOLCHAIN=local GOPROXY=off GOCACHE=/home/zack/.cache/dev-tmp/gelt-go-build go test -race -p 2 ./...` was interrupted after available memory fell to 4.9 GiB and memory PSI rose above zero. `gelt/cmd/black-scholes-demo` passed before interruption; the full Go race gate is incomplete, with no Go test failure observed.
- Exact-head hosted CI has not run on this uncommitted candidate. PR #224 remains draft and must not be merged until native browser install acceptance, the complete Go delivery gates, independent final review and exact-head hosted checks are satisfied.

The CSS filter removal, N11 assertion update, and N16 global no-filter regression were added after this checkpoint. Their build, test, and viewport results must be recorded after final review; pre-remediation results above do not certify these latest edits.
