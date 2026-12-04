---
title: Recorded evidence workspace accessibility and honest display
status: candidate-pending-final-review-and-verification
baseline: 4d32cfe9daa9ba8b74698aa365161d97bc27e873
implementation: d67996962c0e4b0ba205c229cf69becc7dc6785a
live_actions: none
---
# Recorded evidence workspace accessibility

This implementation is a presentation-only extension of draft PR #114. The user-facing
workspace remains read-only and production trading remains disabled. No account, provider,
runtime, order lifecycle, policy, credentials, or data-access logic is added or changed.

## Implemented behavior

- Shared navigation identifies the actual selected destination and gives it an explicit
  non-color cue; home workflow steps are an ordered list with unchanged destinations.
- Recorded history has explicit UTC column labels, a named keyboard-focusable horizontally
  scrolling table region, and distinct accessible "Open timeline" names for repeated
  rows. The names use the visible row position, instrument and existing timestamp rather than
  exposing internal record identifiers. Row values, visible button text, selected record,
  ordering, freshness and disabled-state checks are unchanged.
- Research evidence uses document scrolling with the numeric table's horizontal scrolling
  retained, explicit empty/unavailable recovery language, readable headings and labels for
  blank supplied metadata, input preview/disclosure, and truthful display precision limits.
  Original archived evidence, nonblank text, provenance meaning and disclosed values are unchanged.
- Recorded simulation presentation distinguishes empty from unavailable data and valid zero-event
  history, labels existing regions and heading hierarchy, provides non-color selection cues
  and clears a stale presentation notice on deselection. No simulation or execution semantics change.
- The existing import inventory accounts for precisely the changed V2 paths. The protected research
  browser now requires actual wheel and keyboard navigation of the document, asserts that the
  workspace is not a nested vertical scroll container, and still requires visible end content
  on both desktop and narrow viewports.

## Verification evidence (local candidate, 2026-12-04)

Pinned install: Go 1.26.1, Node 22.23.5 (npm 10.9.9), Python 3.12.14, uv 0.12.19.
Locked npm and uv installations succeeded; system defaults were not changed. Go build,
race tests and vet, V2 build/import verification, 10 history tests and 118 focused
presentation tests passed. Full scientific test/replay/package extraction/parity checks
passed (97 tests, 18 reference checks, 27 finite JSON parity cases). Chrome
158.0.8127.107, with sandbox retained, passed protected synthetic history (11 stages),
research HTTP and browser, owner-entry, and recorded simulation browser gates. Actual
research browser wheel and End reached numeric/final content at desktop and narrow widths.
V2 offline smoke passed with execution disabled and no provider calls.

Initial environment failures remain part of the evidence: /tmp was an unsupported
tmpfs; a project-local directory had group-writable ancestors. The unchanged security
checks accepted a separate private local SSD directory with safe ancestors. Chrome's
UNIX socket path length required a shorter private fixture root. No guard, deadline,
platform or CI workflow was relaxed. The stale nested-scroll test failed before correction;
its stronger document-scroll assertion then passed. An initial complete V2 test run
had one five-second timeout in an unchanged worker test under competing workload.
A subsequent unchanged full suite with three test workers passed 18 server tests,
2,165 worker/web tests (28 configured skips), and 59 script tests, with zero failures.
The timeout threshold was unchanged. This is local verification, not hosted CI,
assistive-technology conformance, release acceptance or authorization to trade.

The history-action multi-row fix received independent review with no blocker/high
findings; the scroll-assertion correction received independent and adversarial
review with no blocker/high findings. Final full-diff review and exact-head
verification remain separate pre-publication gates.

## Changed paths

- tests/research-browser/run.mjs
- v2/IMPORT-MANIFEST.json
- v2/web/app/globals.css
- v2/web/app/history/page.tsx
- v2/web/app/layout.tsx
- v2/web/app/page.tsx
- v2/web/app/research/evidence-detail.tsx
- v2/web/app/research/page.tsx
- v2/web/app/research/research.module.css
- v2/web/components/HistoryUtcTimestamp.tsx
- v2/web/components/RecordedEvidenceSummary.tsx
- v2/web/components/ResearchLibraryAvailability.tsx
- v2/web/components/SimulationWorkspace.tsx
- v2/web/components/WorkspaceNavigation.tsx
- v2/web/lib/gelt-home.test.ts
- v2/web/lib/history-table-scroll-region.test.ts
- v2/web/lib/history-utc-timestamp.test.ts
- v2/web/lib/recorded-evidence-summary.test.ts
- v2/web/lib/recorded-list-message.test.ts
- v2/web/lib/research-heading-states.test.ts
- v2/web/lib/research-layout-style.test.ts
- v2/web/lib/research-library-availability.test.ts
- v2/web/lib/research-unavailable-recovery.test.ts
- v2/web/lib/research-view.test.ts
- v2/web/lib/simulation-empty-event-history.test.ts
- v2/web/lib/simulation-panel-style.test.ts
- v2/web/lib/simulation-result-heading.test.ts
- v2/web/lib/simulation-selection-clear.test.ts
- v2/web/lib/workspace-navigation.test.ts
- docs/specs/Gelt-Recorded-Evidence-Workspace-Accessibility.md
