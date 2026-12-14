---
type: Specification
title: "UI and Ops PR 255 — Synthetic daemon evidence"
description: "Read-only V2 fixture parser and synthetic demo presentation."
timestamp: "2026-12-14T01:46:00Z"
updated: "2026-12-14"
status: "Draft pending exact-head review"
---

# Synthetic daemon evidence

## Scope and behavior

`parseDaemonFixture(text, asOfMs)` reads one in-memory JSON fixture labeled
`provisional-synthetic-daemon-v0`. Only a complete, valid observation aged
0–59,999 ms returns readings. These include the UTC observation time, reported
process health, covered and expected input counts, exact two-decimal USD spend
and budget strings, and an explicit clear or halted lockout. Partial coverage
and overspend remain visible. Neither determines lockout or grants authority.

The parser requires exactly eight fields and limits input to 1,024 UTF-16 code
units. Extra or duplicate keys, malformed readings and future times cannot
produce fresh evidence. Explicit `unavailable` takes precedence over `unknown`.
Absent either marker, observations aged 60 seconds or more are stale. All
non-fresh results contain only the synthetic label and state, suppressing
even a previous halt. No raw input is echoed.

The shared clock, expiry, coverage universe, spend window, precision and
partial-outage behavior remain proposals for Luna. There is no UI wiring,
daemon or account read, provider call, order action, control route or deployment.

## Demo presentation and completion report

Base `68b5a4626ee32b208526c1afec7a7a2e745d8727`. The default workspace
has no daemon demo mode. The simulation page presents recorded runs and the
paper journal presents selected files. Adding fixture health to either could
misrepresent the source. This slice stops at a tested view model.

- `v2/web/lib/daemon-fixture-view.ts` returns no view unless the caller selects
  `synthetic-demo`. It passes supplied text and a fixed reference time to
  `parseDaemonFixture` and labels every view synthetic and provisional.
  Freshness, reported health, input coverage and lockout remain independent.
  No process liveness or authorization is inferred.
- `v2/web/lib/daemon-fixture-view.test.ts` covers disabled mode, explicit
  zeros, partial or complete coverage, overspend, expiry, uncertainty and
  rejected inputs. Only fresh fixtures display exact USD strings. Provider
  cap evidence always reads `Unavailable`, even with a zero fixture budget.
- `v2/IMPORT-MANIFEST.json` registers both files and their SHA-256 hashes.
- `docs/specs/UI-Ops-PR255-Synthetic-Daemon-Evidence.md` records this change.

Local Node 22.22.1 and cached Vitest 5.1.2 passed 8/8 tests with
`vitest run --root v2 --maxWorkers 1 --no-cache web/lib/daemon-evidence.test.ts web/lib/daemon-fixture-view.test.ts`.
`node v2/scripts/verify-import.mjs` passed for 615 candidate files.
No host data, wall clock, page, controls or endpoints are involved.
Hosted browser checks cover existing screens. They cannot demonstrate a
rendered daemon view. See the new draft for exact-head CI and review status.

## PR 255 changed files

- `v2/web/lib/daemon-evidence.ts` implements the parser and result types.
- `v2/web/lib/daemon-evidence.test.ts` supplies synthetic fixtures and regression tests.
- `v2/docs/daemon-evidence.md` records the proposed field contract.
- `v2/IMPORT-MANIFEST.json` registers the three V2 additions and their SHA-256 hashes.
- `docs/specs/UI-Ops-PR255-Synthetic-Daemon-Evidence.md` records this specification and completion evidence.

## PR 255 verification and review

Base `aa54d4d61947cf54f64e275ef78678598ccb67ce`. The first draft failed import
inventory verification. Adding the missing manifest entries fixed that failure.
On prior head `6b99b5dc987ff515f525d4ba3fa1020447b7270e`,
[Go CI](https://github.com/Zkrausman/Gelt/actions/runs/49192341156) and
[V2 tests, build, smoke, browser and scientific checks](https://github.com/Zkrausman/Gelt/actions/runs/49192341282)
passed. Independent functional and adversarial reviews found no blocker or
high-severity issue on that head.

The revision adding this report changes only this file relative to the prior
head. Local checks for the report candidate used Node 22.22.1 and cached Vitest
5.1.2. The focused command `vitest run --root v2 --maxWorkers 1 --no-cache web/lib/daemon-evidence.test.ts`
passed 4/4. `node v2/scripts/verify-import.mjs` passed for 613 candidate files.
PyYAML parsed the frontmatter, the five paths matched the base diff, and
`git diff --check` passed. Broad suites run on hosted CI only for this slice.

[PR 255](https://github.com/Zkrausman/Gelt/pull/255) subsequently merged as
`2a5822e67b567c57b3224bb6ced5c929e2479fd5`. Those checks apply to the parser
revision only.
