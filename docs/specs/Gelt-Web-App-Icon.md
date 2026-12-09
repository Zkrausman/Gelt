---
type: specification
title: Gelt Web App Icon
description: Transparent delta and precision-dial mark for the Gelt web app.
status: implemented
timestamp: 2026-12-09T00:00:00Z
---

# Gelt Web App Icon

## Purpose

Give the Gelt web app an original analytical mark: a prominent delta triangle over a calibrated circular precision dial. The design uses Relay amber `#FFD05B` with Carbon `#201F21` as a supporting outline and maskable background. The primary artwork has no background, so it remains usable on light and dark surfaces.

## Delivery

- `v2/web/public/gelt-delta-master.svg` is the transparent detailed master with fine radial graduations, major ticks, inner and outer rings, and the heavier delta triangle.
- `v2/web/app/icon.svg` is the simplified, larger-stroke browser and app icon without fine ticks.
- `v2/web/public/gelt-delta-maskable.svg` supplies a Carbon-backed mark sized within the maskable safe area.
- `v2/web/app/manifest.ts` declares the browser-independent app manifest and normal/maskable icons.
- No external images, fonts, scripts, or new dependencies are used. The change does not alter application or trading behavior.

## Changed files

- `v2/web/app/icon.svg`
- `v2/web/app/manifest.ts`
- `v2/web/public/gelt-delta-master.svg`
- `v2/web/public/gelt-delta-maskable.svg`
- `v2/IMPORT-MANIFEST.json`
- `docs/specs/Gelt-Web-App-Icon.md`

## Verification evidence

- Python standard-library XML parsing and geometry, palette, transparency, and maskable-background assertions passed for all SVGs.
- `node v2/scripts/verify-import.mjs`: passed (82 upstream paths and 608 candidate files).
- `git diff --check`: passed.
- Hosted Go CI run 477 and V2 offline foundation run 175 passed on implementation commit `ffdd066ab0ae9f1176c4615ed3914ecf4f687b7e`; all reported jobs succeeded, including V2 import tests, build, smoke, and browser acceptance.
