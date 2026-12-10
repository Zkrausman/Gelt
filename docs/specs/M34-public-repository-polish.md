---
ticket: M34
title: Public repository documentation polish
status: implemented
date: 2026-12-08
---

# M34: Public repository documentation polish

## Objective

Give new readers an accurate route from the repository landing page to a
working, synthetic offline example, and provide matching public wiki pages.
The documentation must distinguish supplied analytical inputs, optional local
observation journaling, the Alpaca paper-only tier, and locked real-money/live
operation.

## Implemented behavior

- Replaced the stale root README with a concise project introduction, actual
  synthetic desktop/mobile desk screenshots, architecture diagram, feature and
  acceptance boundaries, Linux build/test instructions, offline M29/M30
  quickstart, optional M31 journal disclosure, and existing guide navigation.
- Added deterministic synthetic M29 input, M30 explicit vertical structure,
  and M31 unavailable-status examples.
- Added source pages for the GitHub wiki: Home, Quickstart, Architecture, Usage,
  Testing, and sidebar navigation. These pages mirror the README boundaries.
- Added no code, dependency, broker, trading, hook, workflow, or repository
  setting changes.

## Changed files

`README.md`; `docs/assets/options-desk-desktop.png`;
`docs/assets/options-desk-mobile.png`; three files under `docs/examples/`;
six files under `docs/wiki/`; this specification.

## Verification

- `go test ./...` — passed.
- `go test -race ./...` — passed.
- `go vet ./...` — passed.
- `go build ./...` — passed.
- `npm --prefix v2 test` — attempted with local Node.js 24.21.0 and exited 1:
  432 tests across 25 files failed with storage-related `unavailable` errors;
  1,830 tests passed and 28 were skipped. This local run is not a pass.
- `npm --prefix v2 run build` — passed with local Node.js 24.21.0.
- `npm --prefix v2 run test:smoke` — attempted with local Node.js 24.21.0 and
  exited 1 when an existing observed-evidence storage check reported
  `unavailable`; this local run is not a pass.
- README local-link check — 13 links checked, no broken local links.
- All three synthetic examples parsed as JSON.
- `git diff --check` — passed.
- Built `cmd/gelt` quickstart: M29 enrichment and M30 explicit-structure commands
  completed on the synthetic examples; optional M31 round trip completed in an
  isolated temporary home and reported its observation round trip.
- V2 local options desk development server returned HTTP 200 for
  `/options-desk` on the synthetic fixture.
- Local pinned lint executables were unavailable; exact-source CI remains the
  delivery gate for pinned golangci-lint and govulncheck.

## Delivery evidence

Independent and adversarial reviews of the complete candidate diff reported no
remaining blocker/high findings. Exact-head CI and repository publication
evidence are recorded with the pull request and final delivery report.

## Follow-up: brand and contributor navigation (2026-12-10)

The repository README now displays the owner-approved transparent Gelt mark,
states the current Linux/V2 development status, and links to a contributor guide.
The guide documents the supported contribution path and existing operating
boundaries. The in-repository wiki source and sidebar include a matching
Contributing page. The GitHub wiki is a separately managed publication target;
this source change does not update its current pages or alter repository
visibility.

The README asset `docs/assets/gelt-mark.png` is an unchanged copy of the
owner-approved 2048×1152 PNG. Its SHA-256 is
`2ed2dc3193cb4939fd7cbc9e2aa004adb619979e1cab9609a6d057c398d7e55f`.

Changed files for this follow-up: `README.md`, `CONTRIBUTING.md`,
`docs/assets/gelt-mark.png`, `docs/wiki/Home.md`, `docs/wiki/_Sidebar.md`,
`docs/wiki/Contributing.md`, and this specification.

Focused local verification checked relative links and image sources in the
changed documentation pages and confirmed the approved asset hash. Exact-head
hosted CI and independent review evidence are recorded with the follow-up pull
request; no local heavy checks, provider calls, or broker/order operations were
run for this documentation change.
