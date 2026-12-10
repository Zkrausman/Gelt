---
ticket: M36
title: Read-only M18 paper journal
status: implemented
date: 2026-12-10
---

# M36: Read-only M18 paper journal

## Objective

Provide a read-only V2 page for inspecting a user-selected M18 control snapshot
and its historical risk and breaker observations. The page must not contact a
broker, runner, or account, and its presentation must not imply that local JSON
proves a paper account or current runtime state.

## Implemented behavior

- Added the `/paper-journal` route and shared navigation entry.
- Added a bounded parser for the 16 KiB Go M18 control snapshot. It rejects
  duplicate or unknown fields and validates the Go schema's UTC timestamp,
  initialization, equity ordering, lockout, breaker, and reconciliation
  invariants. It also rejects a breaker lockout reason when the breaker flag is
  clear, an inconsistent combination tolerated by the Go decoder.
- The control parser returns a display-only view that omits account IDs, equity
  values, and pending client-order IDs. The file picker also withholds the
  selected filename.
- Reused the strict M31 observation journal parser for historical M18
  observations. Rendered rows are marked caller-supplied and unverified, and
  sorted newest-first using the full RFC3339 nanosecond timestamp precision.
- Labels the paper/mock origin as unverified because the selected file schema
  does not authenticate account mode or source provenance.
- Added responsive desktop/mobile browser acceptance with synthetic control
  data, the deterministic M31 fixture, rendered-data redaction checks, and
  local-request-only enforcement.
- Added parser regression tests and updated the V2 source inventory.

## Changed files

- `v2/web/app/paper-journal/page.tsx`
- `v2/web/components/PaperJournal.tsx`
- `v2/web/components/PaperJournal.module.css`
- `v2/web/components/WorkspaceNavigation.tsx`
- `v2/web/lib/options-desk.ts`
- `v2/web/lib/options-desk.test.ts`
- `v2/web/lib/paper-journal.test.ts`
- `v2/web/lib/workspace-navigation.test.ts`
- `v2/IMPORT-MANIFEST.json`
- `tests/research-browser/paper-journal.mjs`
- `.github/workflows/v2.yml`

## Verification

- `node v2/scripts/verify-import.mjs` — passed; all 610 candidate files match
  the V2 source inventory.
- `node --check tests/research-browser/paper-journal.mjs` — passed.
- `git diff --cached --check` — passed across all 11 staged files.
- Focused M18 parser tests and full V2 tests/build/smoke/browser gates: required
  from exact-source hosted CI. Local V2 dependencies are not installed in this
  worktree, and local browser/build execution is deferred to the serialized
  verification slot.
- Hosted browser acceptance checks desktop/mobile rendering, redaction of
  account/equity/client-ID sentinels, absence of external/API requests, and
  browser console errors.

## Follow-up chronology correction

The parser previously sorted accepted RFC3339 timestamps using JavaScript
`Date.parse`, which collapses sub-millisecond differences. A regression now
places two observations eight nanoseconds apart in reverse order and confirms
that the newer row renders first. The parser compares parsed integer
nanoseconds and computes that value once per row.

- Focused `vitest run v2/web/lib/options-desk.test.ts` — passed (7 tests).
- `v2/node_modules/.bin/vitest run v2/web/lib/options-desk.test.ts` — passed
  (7 tests); used cached dependencies from a worktree with a byte-identical
  V2 lockfile, without installing or adding dependencies.
- `node v2/scripts/verify-import.mjs` — passed after refreshing both changed
  source hashes in the inventory.
- `git diff --check` — passed.
- Gelt Continuous Integration #530 and V2 offline foundation #196 passed on
  the code-fix commit `9ae86859ddd8d832095ab70360f0f8ec1cae2251`:
  [Gelt CI](https://github.com/Zkrausman/Gelt/actions/runs/48599831223) and
  [V2 CI](https://github.com/Zkrausman/Gelt/actions/runs/48599830345). V2 CI
  included the M36 read-only paper-journal browser acceptance.
- Exact-source hosted checks will rerun on the spec-closeout commit before
  merge.

## Uninitialized control state clarity

An uninitialized control snapshot now renders its default-false breaker,
lockout, and reconciliation fields as “Not initialized.” This prevents absent
runner baseline data from appearing to confirm a clear state. Recorded true
breaker or lockout signals and their reason remain visible even before account
initialization. An uninitialized session date and absent lockout reason are
also labeled “Not initialized”; initialized snapshots retain their existing
state labels.

- Added parser regressions for zero-value uninitialized flags and a recorded
  operator kill-switch lockout before account initialization.
- Extended the synthetic browser acceptance to verify the rendered unknown
  state and preservation of the explicit pre-initialization lockout signal.
- `vitest run v2/web/lib/paper-journal.test.ts` — passed (13 tests), using
  cached dependencies from a worktree with the identical V2 lockfile hash
  `637637be00aeeb761237b84b67498703bd68d54ffb9d869b5fcb5a073f83d31e`; the
  temporary local dependency link was removed after the test.
- `node --check tests/research-browser/paper-journal.mjs` and
  `git diff --check` — passed.
- Inventory verification, independent review, and exact-head hosted checks are
  recorded after completion.

## Safety boundary

The page contains no server route, provider client, polling, execution control,
or write action. A schema-valid selected file remains unverified caller input;
it does not establish source authenticity, account identity, paper or mock
mode, or current runner health.
