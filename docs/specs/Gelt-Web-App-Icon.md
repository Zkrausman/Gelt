---
type: specification
title: Gelt Web App Mark
description: Owner-approved modern transparent PNG used unchanged as the Gelt web app icon and header mark.
status: implemented
timestamp: 2026-12-09T00:00:00Z
---

# Gelt Web App Icon

## Purpose

Use the exact owner-approved modern option #3 as the Gelt browser, app, and header mark. Preserve its transparent PNG bytes, native proportions, and geometry. The header applies no crop, backing, or image optimization.

## Delivery

- `v2/web/app/icon.png` is the owner-approved transparent PNG in the Next.js app icon route. Its SHA-256 is `2ed2dc3193cb4939fd7cbc9e2aa004adb619979e1cab9609a6d057c398d7e55f`, matching the supplied source.
- The Next.js icon route is `/icon.png`; both `v2/web/app/manifest.ts` and `v2/web/components/WorkspaceNavigation.tsx` use it. The normal manifest entry declares the source dimensions and `purpose: 'any'`; there is no maskable variant.
- `v2/web/components/WorkspaceNavigation.tsx` uses the image in an accessible `Gelt home` link. The source keeps its 2048×1152 aspect ratio and is not optimized or transformed.
- `v2/web/app/globals.css` renders the mark at 72 px wide on desktop and 64 px below 600 px, with proportional height and no background. A light-theme filter is conditional on `html[data-theme="light"]`; the current V2 shell uses its dark palette and does not set that attribute, so the filter is dormant and the mark keeps its approved colors.
- No new dependencies or trading behavior changes.

## Changed files

- `v2/web/app/icon.png`
- `v2/web/app/icon.jpg` (removed)
- `v2/web/app/manifest.ts`
- `v2/web/components/WorkspaceNavigation.tsx`
- `v2/web/app/globals.css`
- `v2/web/lib/workspace-navigation.test.ts`
- `v2/IMPORT-MANIFEST.json`
- `docs/specs/Gelt-Web-App-Icon.md`

## Verification evidence

- The owner reference and installed PNG SHA-256 match at `2ed2dc3193cb4939fd7cbc9e2aa004adb619979e1cab9609a6d057c398d7e55f`.
- On refreshed code head `3c8bda6`, `node v2/scripts/verify-import.mjs` passed (82 upstream paths and 610 candidate files), and focused Vitest passed: 19 shared-navigation tests plus 12 Paper Journal tests (31 total). Navigation assertions cover the asset hash, responsive widths, conditional theme selector, manifest route and dimensions, and absence of maskable purpose.
- With this specification-only closeout update pending, the 31 focused tests and import inventory check passed again; `git diff --check` passed. No code or image bytes changed after `3c8bda6`.
- Hosted Gelt CI #524 and V2 offline foundation #194 passed on refreshed code head `3c8bda6`. The final documentation-only closeout head must also pass exact-head checks before merge.
- Fresh functional and adversarial reviews of the refreshed code head found no code blocker or high-severity finding. The light filter remains conditional because the current shell has no light-theme state setter.
- The desktop and narrow/mobile visual inspection has not been performed and remains an acceptance gate. The automated browser suite does not directly verify this logo's appearance or target-platform app-install selection.
- The manifest declares only the supplied 2048×1152 RGBA image with `purpose: any`; target-platform installation selection remains unverified. No maskable or alternate icon is declared.
- PR #224 remains draft and must not be merged until the desktop/narrow-mobile visual inspection and app-install selection gate are complete, in addition to passing checks on its final exact head.
