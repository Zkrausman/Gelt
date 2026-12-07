---
type: Specification
title: M17 supplied read-only options evidence view
timestamp: 2026-12-06T00:00:00Z
status: implementation-candidate
execution_enabled: false
---

## Scope

Extends the M16 `/options-fixture` page with a separate, local-only evidence
panel. The fixed fictional teaching table, responsive layout, empty/malformed
fixture examples, and focused workspace remain. A user explicitly chooses a
saved UTF-8 report file no larger than 256 KiB; no default file, account query,
provider request, API route, upload, persistence, credential lookup, trading
control or execution integration is added. The file is read into browser memory
only; selecting another file clears prior state immediately and an obsolete
asynchronous read cannot repopulate cleared or replaced content.

The panel recognizes existing CLI output shapes from `shadow-status`,
`shadow-metrics`, `shadow-receipt`, `options-chain` (offline fixture and explicit
read-only lookup modes), and the fixed `paper-account` success confirmation.
It renders supplied text as escaped text, preserving numeric lexemes, explicit
zero, N/A and unknown values; it does not recompute metrics, invent rows,
interpret the account confirmation as a balance/identity/permission result,
or read raw journals, raw account payloads or credential files. Recognizing
these bounded report shapes is not independent source authentication or semantic
revalidation; the CLI remains responsible for journal and provider validation.
The account confirmation is accepted only as the exact existing fixed text.

The source label differentiates recorded simulation reports, synthetic receipt,
offline options fixture, supplied market-data lookup report, and paper-account
confirmation. Every supported CLI output lacks a report-level timestamp, so the
UI explicitly reports it N/A. Only embedded syntactically valid UTC record times
from synthetic receipt `recorded_at` and option report `at=` observations are
listed, preserving supplied precision; no expiry date, local file timestamp or
browser clock is substituted. The original report remains visible. Empty,
unsupported/malformed, oversized and unavailable states display no report.

## Implementation and test scope

- `v2/web/components/SuppliedOptionsEvidence.tsx`: local file selection,
  generation-fenced clearing and textual display.
- `v2/web/lib/supplied-options-evidence.ts` and `.test.ts`: bounded CLI format
  recognition and synthetic tests; no new data adapter or provider dependency.
- `v2/web/components/FictionalOptionsView.tsx`, `v2/web/app/globals.css`:
  separate labels and responsive wrapping.
- `tests/research-browser/options-fixture.mjs`: existing sandboxed actual-Next
  browser gate extended to local report selection, source/time labels,
  no document overflow, retained M16 states, synthetic receipt, account-only
  confirmation, unsupported/empty/oversize rejection and keyboard clearing;
  external/API page requests remain forbidden.
- `v2/IMPORT-MANIFEST.json`: updated source/import inventory; lockfiles and
  runtime dependencies unchanged.

No provider operation or actual account/order evidence is verified here.

## Candidate verification

Linux Go 1.26.1 build, vet, race suite and `git diff --check` passed. Node
22.23.5/npm 10.9.4 with the retained V2 lock and private ext4 TMPDIR: focused
format tests (9), V2 full tests (18 server, 2,205 worker/web passed with 28
retained conditional skips, 59 script tests), import inventory (584 files),
production build and offline smoke all passed. Two-fork test concurrency was
used locally to avoid previously evidenced machine contention, without changing
test deadlines or guards. Python 3.12.14 scientific verification passed 97 tests
and 18 replay checks (evidence SHA-256
`e175c4b724eb3b550bcf358f5dc4567ce54978be0c6428f45a9070fd03455e2b`).

Actual sandboxed Chrome 158.0.8127.107/Playwright 1.56.1 browser acceptance
passed on 1280×800 and 375×812 viewports. The final synthetic evidence screenshots
were visually inspected: supplied text wraps without document overflow, distinct
source and embedded-time labels remain readable, and the fictional table remains
separate. Screenshot hashes:

- `supplied-desktop.png`: `32b00e7cef554b249a288a4d3011476375b18714682c3b031a477b96cc0158b2`
- `supplied-narrow.png`: `25fae94019128ef683c70e8aa01c90e5da76dc2ea2dea47736263fa8bfbfbd58`

The existing M16 browser CI gate and screenshot retention carry the added
checks; protected-browser and package/scientific hosted gates remain unchanged
and must pass on the final reviewed PR before delivery. Candidate awaits review.
