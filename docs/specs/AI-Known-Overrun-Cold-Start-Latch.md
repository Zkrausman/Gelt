---
type: specification
title: AI Known-Overrun Cold-Start and Recovery
status: candidate
ticket: Gelt Luna PR02 B01/B02
base: 5fe1e1c24909c59b79c335fac587fa27530ea73e
updated: 2026-12-13
---

# AI Known-Overrun Cold-Start Latch

## Scope

Records the B02 durable fallback latch and adds the B01 cold-process recovery
proof from the reviewed December 31 Luna sequence. These are offline/mock
ledger changes; they do not enable a provider path or establish the remaining
PR02 vectors.

## Implemented behavior

- The SQLite ledger has `ai_budget_overrun_latches`, keyed by reservation ID
  and constrained to positive reserved cost with actual cost greater than the
  reservation.
- Overrun handling still closes the process-local admission guard first. If
  updating the reservation row fails, one conditional `INSERT ... SELECT`
  validates the reservation ID, exact reserved amount, status and prior actual
  amount while writing the separate latch. A matching existing latch is
  idempotent; an absent or mismatched reservation fails closed. A successful
  latch write returns an error that preserves the failed update while
  distinguishing the durable global fence. If both writes fail, the error
  states that restart denial cannot be guaranteed.
- Every reservation transaction checks durable overrun latches before
  admission. A latch blocks new months as well as the reservation month; the
  transaction rolls back the attempted month row.
- The B02 regression uses a fixed synthetic subprocess. The parent creates a
  private temporary fixture directory, fixed database filename, and random
  identity marker. The child accepts only that directory, marker, and fixed
  helper mode; it does not accept a database path or SQLite URI parameters and
  rejects paths outside the test temp root, symlinks, unmarked fixtures, and
  `?`, `#`, or `%` in fixture paths. One validated DSN builder produces the
  escaped SQLite path for both explicit read-only and existing-file read/write
  opens. Before opening the migrating store, the child verifies the reserved
  row, 120/121 micro-USD latch, and absence of a January budget row using a
  read-only connection. It verifies the same fixture again through the migrated
  store connection before admission. Negative tests confirm unmarked fixtures
  are not migrated and URI-sensitive paths leave both the fixture database and
  a decoy destination unchanged. The cold process then denies January without a
  pause flag, actual amount, or in-memory state passed from the parent.
- A second offline fault case makes both the reservation update and fallback
  latch write fail. It checks that the process-local guard denies further work
  and the returned error does not claim restart protection.
- The B01 D1 regression fails synthetic receipt insertion and pause settlement
  after one fake response reports 121 micro-USD against a 120 micro-USD hold.
  It preserves an unknown December reservation with actual 121, held 120,
  spent 0, no receipt, no persisted pause, and no fallback latch. A fixed child
  receives only the private fixture identity and B01 scenario, preflights the
  exact database read-only, rechecks it after opening the store, and attempts a
  fresh January adapter evaluation. The child must deny before fake transport,
  with no January budget or reservation row. The parent then reconciles the
  matching December amount once, verifies the pause, replays the same evidence,
  and confirms held/spent totals remain unchanged.

## B02 baseline files

- `pkg/ai/budget_store.go`
- `pkg/ai/unsettled_known_overrun_test.go`
- `docs/specs/AI-Known-Overrun-Cold-Start-Latch.md`

## B01 candidate files

- `pkg/ai/unsettled_known_overrun_test.go`
- `docs/specs/AI-Known-Overrun-Cold-Start-Latch.md`

## Verification evidence

The pre-fix B02 subprocess regression failed as expected: a fresh January
request was admitted (`error=<nil>`) after the reservation-marker write failed.
The B02 candidate's 13 focused offline `pkg/ai` tests passed on exact head
`7cd22edc7fe640bcc77ffe9513a2933fd346a687` using cached Go 1.26.8 with module
and checksum lookups disabled. Exact-head CI run 49172778375 passed, the
independent review was CLEAN, and the pinned Go 1.26.12 full race suite exited
0 on that same head. B02 merged as `5fe1e1c24909c59b79c335fac587fa27530ea73e`;
post-merge master CI run 49174178078 passed.

The B01 focused selector passed after exact-review corrections, with Go 1.26.12
and module downloads disabled. The fixed January child uses the same 100/20
token limits and 120 micro-USD bound as the December reservation. Immediately
after denied admission, the child rechecks the unknown December liability before
reporting success; it also checks that no January reservation exists.

```sh
GOTOOLCHAIN=go1.26.12 GOENV=off GOPROXY=off GOFLAGS= TMPDIR=/home/zack/.cache/dev-tmp/gelt-pr02-focused-tmp GOTMPDIR=/home/zack/.cache/dev-tmp/gelt-pr02-focused-tmp go test -p 2 -count=1 -run '^(TestUnsettledKnownOverrunBlocksAdmissionAcrossUTCMonthReopen|TestUnpersistedKnownOverrunBlocksColdProcess|TestUnpersistedKnownOverrunColdChildRejectsUnmarkedFixture|TestUnpersistedKnownOverrunColdChildRejectsURISensitivePathWithoutWrites|TestKnownOverrunLatchRequiresMatchingReservation|TestUnpersistedKnownOverrunLatchFailureWarnsRestart)$' -v ./pkg/ai
```

The B01 selector exited 0 with all six top-level tests passing after those
corrections. `gofmt` and `git diff --check` passed. Exact-head independent
review and hosted lint/CI are still pending for B01. No full or race suite has
been run on this candidate; the B02 race receipt does not qualify the changed
B01 source.

## Limits

The latch is intentionally not cleared automatically. The B01/B02 proofs do
not implement the full supervised ledger, independent store identity, trusted
settlement evidence, rollback detection, process-separated admission
serialization, or handling for wholesale database loss/replacement. B03-B07
remain open. If both the reservation update and latch insert fail, only the
current process can be kept paused; the error reports that limitation. No
provider calls, paid model calls, credentials, orders, daemon launch or
deployment are part of this change.
