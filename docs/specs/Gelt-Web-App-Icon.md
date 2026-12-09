---
type: specification
title: Gelt Web App Icon
description: Owner-approved supplied JPEG used unchanged as the Gelt web app icon.
status: implemented
timestamp: 2026-12-09T00:00:00Z
---

# Gelt Web App Icon

## Purpose

Use the exact owner-approved logo artwork as the Gelt browser and app icon. The artwork is copied byte-for-byte from the supplied JPEG; it is not redrawn, recolored, cropped, masked, or overlaid.

## Delivery

- `v2/web/app/icon.jpg` is the original JPEG in the Next.js app icon route. Its SHA-256 is `f96eb85d26ac20b127abc9613ce556c880cb67c1624ed083ca749fa733ea2f5a`, matching the owner-supplied source.
- `v2/web/app/manifest.ts` declares the same normal JPEG icon.
- No new dependencies or trading behavior changes.

## Changed files

- `v2/web/app/icon.jpg`
- `v2/web/app/manifest.ts`
- `v2/IMPORT-MANIFEST.json`
- `docs/specs/Gelt-Web-App-Icon.md`

## Verification evidence

- Source and installed JPEG SHA-256 equality: passed; both are `f96eb85d26ac20b127abc9613ce556c880cb67c1624ed083ca749fa733ea2f5a`.
- `node v2/scripts/verify-import.mjs`: passed (82 upstream paths and 606 candidate files).
- `git diff --check`: passed.
- Hosted Go CI run 480 and V2 offline foundation run 178 passed on implementation commit `077c1a86a13951c6673f15bfc11dc818e43c91fe`; both workflows completed successfully, including V2 import tests, build, smoke, and browser acceptance.
