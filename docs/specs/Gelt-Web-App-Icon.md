---
type: specification
title: Gelt Web App Icon
description: Original geometric Gelt icon for the Next.js web app and browser tab.
status: implemented
timestamp: 2026-12-09T00:00:00Z
---

# Gelt Web App Icon

## Purpose

Provide an original, distinctive mark for the Gelt web app using a strong
geometric silhouette and the app's deep-green, mint, and amber palette. The
open circular path forms a G and ends at an amber relay point, joining the
brand initial with a concise finance and analytics signal.

## Delivery

- `v2/web/app/icon.svg` is the SVG master and uses the Next.js app icon route,
  which also serves the browser icon.
- The mark uses no external images, fonts, scripts, or new dependencies.
- The icon does not change application behavior or trading capabilities.

## Changed files

- `v2/web/app/icon.svg`
- `docs/specs/Gelt-Web-App-Icon.md`

## Verification evidence

- Python's standard-library XML parser accepted `v2/web/app/icon.svg`.
- `git diff --check` passed.
- Hosted CI on the exact reviewed commit: pending.
