---
ticket: FLEET-468
title: Read-only Paper Journal in Terminal Cobalt
scope: Offline evidence from a single exported BRK150 window
status: draft
routine: false
activation: false
---

# Paper Journal

Open **Safety & health** on the Terminal Cobalt home page (`/#safety`).
The card shows saved evidence. It cannot establish daemon liveness, trading
authority, balances or P&L. No account, order or service calls are involved.

## Receipt contract

At startup, `GELT_PAPER_JOURNAL_DIR` may specify an absolute directory
containing an offline copy of one window's exported receipt. There is no
default or request-selected path. Never point this viewer at private Paper
state. The reader rejects linked directories and files and the reserved
Paper directory name. It reads at most 64 KiB of receipt data plus one
oversize detection byte and accepts regular files only.

The BRK150 window writer publishes `terminal` as a plain JSON summary.
Only when that file is absent does the reader check `progress`, whose
first 64 bytes are the lowercase hex SHA-256 of the JSON checkpoint.
A corrupt final receipt never falls back to older progress. The checksum
detects accidental damage and provides no proof of origin. The response
projects only the UTC slot date from Expires, receipt state, decision,
pair and gap counts, last accepted pair time and two percentages.
Missing, invalid and unconfigured sources return `{"status":"UNAVAILABLE"}`.

Coverage divides accepted BTC and ETH pairs by observed slots (pairs plus
gaps). The gap rate uses the same denominator. Both use exact arithmetic
and two-place WireDecimal strings. Zero counts remain visible. Before any
observations, rates and last sample are absent. The percentages describe
recorded slots only. A checkpoint has no implied running status.

## Changes

- `pkg/server/static.go` registers only `/api/v1/paper-journal` on the
  existing telemetry mux. GET returns JSON. HEAD has no response body.
  Other methods return 405 with `Allow: GET, HEAD`.

- `pkg/server/cobalt_journal.go` and `pkg/server/cobalt_journal_test.go`
  implement and test the bounded projection, checksum and method handling.
- `pkg/server/cobalt.go` and `pkg/server/cobalt.html` render the journal
  alongside the existing policy and observer cards.
- `pkg/server/cobalt_pixels_test.go` exercises the existing terminal routes
  with isolated temporary receipts and empty report settings.
- `docs/specs/FLEET-468.md` records verification and approval status.

## Pixel inspection

`go test -p 2 -tags cobalt_pixels -v -run '^TestCobaltPixels$' -count=1 ./pkg/server`
passed in 2.908s using pinned Playwright 1.56.1 from the existing local
browser package via NODE_PATH. Journal requests were loopback GETs for
the root, terminal CSS, JavaScript and font only. The separate strategy
regression also used loopback state, events and strategy detail. No browser
console errors or warnings appeared.

Visually inspected all four PNGs at native resolution. The populated
fixture shows 283 pairs, 5 gaps, 98.26% coverage and CASH. The unavailable
state shows no inferred numbers. Both states fit above the mobile dock.
The owner pixel gate is pending. Keep the PR in draft.

| Viewport | Populated | Unavailable |
| --- | --- | --- |
| 1366×768 | `/tmp/cobalt-pixels-2948517614/journal-populated-1366x768.png` | `/tmp/cobalt-pixels-2948517614/journal-unavailable-1366x768.png` |
| 390×844 | `/tmp/cobalt-pixels-2948517614/journal-populated-390x844.png` | `/tmp/cobalt-pixels-2948517614/journal-unavailable-390x844.png` |

## Local verification

On Go 1.26.12 at base `06b2ad7`, the four journal tests exercised the
production mux with synthetic exports. GET returned the exact allowlisted
JSON and HEAD returned no body. POST, PUT, PATCH, DELETE and OPTIONS
returned 405. The root still rejects HEAD and the terminal filename is
unreachable as a child route.

- `go test -p 2 -race -count=1 ./pkg/server/...` passed (server 5.706s,
  auth 1.039s).
- `go test -p 2 -v -count=1 ./test/archcheck/...` passed in 0.670s with
  M1=0, W=0, 17=0, M2=5, L=1 and zero new islands.
- New-findings lint, vet and build passed. Local govulncheck used a cached
  December 11 database. The full local Go suites use a temporary launcher
  setting TMPDIR to /tmp for shadow_e2e and GOTMPDIR otherwise.

The one independent review identified a late-start case. The producer
can first record Started at or after Expires, then immediately publish an
expired terminal. The mux regression reproduced UNAVAILABLE at both
boundaries. The correction accepts an expired receipt with no samples,
gaps or decision in this case and still rejects an end before the start.
All four journal tests and the pixel check passed after the correction.
