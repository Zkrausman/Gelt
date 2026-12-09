---
type: specification
title: Gelt Web App Icon
description: Owner-approved supplied JPEG used unchanged as the Gelt web app and header logo.
status: implemented
timestamp: 2026-12-09T00:00:00Z
---

# Gelt Web App Icon

## Purpose

Use the exact owner-approved logo artwork as the Gelt browser, app, and header logo. The JPEG is copied byte-for-byte from the supplied source. The header renders the full square image without cropping or optimization.

## Delivery

- `v2/web/app/icon.jpg` is the original JPEG in the Next.js app icon route. Its SHA-256 is `f96eb85d26ac20b127abc9613ce556c880cb67c1624ed083ca749fa733ea2f5a`, matching the owner-supplied source.
- The Next.js icon route is `/icon.jpg`; both `v2/web/app/manifest.ts` and `v2/web/components/WorkspaceNavigation.tsx` use that served path.
- `v2/web/components/WorkspaceNavigation.tsx` replaces the text wordmark with the original image in an accessible `Gelt home` link.
- `v2/web/app/globals.css` renders the image at 46×46 px on desktop and 40×40 px below 600 px, with `object-fit: contain` and wrapping header navigation.
- No new dependencies or trading behavior changes.

## Changed files

- `v2/web/app/icon.jpg`
- `v2/web/app/manifest.ts`
- `v2/web/components/WorkspaceNavigation.tsx`
- `v2/web/app/globals.css`
- `v2/web/lib/workspace-navigation.test.ts`
- `v2/IMPORT-MANIFEST.json`
- `docs/specs/Gelt-Web-App-Icon.md`

## Verification evidence

- Source and installed JPEG SHA-256 equality: passed; both are `f96eb85d26ac20b127abc9613ce556c880cb67c1624ed083ca749fa733ea2f5a`.
- `node v2/scripts/verify-import.mjs`: passed (82 upstream paths and 606 candidate files).
- `git diff --check`: passed.
- Focused navigation Vitest: passed (17 tests).
- Local Playwright CLI 0.1.25 screenshots at 1440×900 and 375×812: passed; the image loaded at 2048×2048, the accessible home link and navigation rendered, and the header remained within the viewport with mobile navigation wrapping.
- Local browser console after correction: 0 errors and 0 warnings; all current icon requests returned HTTP 200. An initial local check exposed the incorrect `/icon` route; it was corrected to `/icon.jpg` and covered by N12/N13 assertions.
- Hosted exact-head CI and independent review of the final delta are pending.
