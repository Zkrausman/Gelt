---
type: specification
title: AI Known-Overrun Cold-Start Latch
status: candidate
ticket: Gelt Luna PR02 B02
base: 909c61df468844e44956ade8086bf1beba282359
updated: 2026-12-13
---

# AI Known-Overrun Cold-Start Latch

## Scope

Implements only B02 from the reviewed December 31 Luna sequence. When a known
synthetic usage overrun cannot be written to its reservation row, preserve a
separate durable admission latch so a fresh process cannot spend in a later
UTC month. This remains an offline/mock ledger change; it does not enable a
provider path.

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
  rejects paths outside the test temp root, symlinks, and unmarked fixtures.
  Before opening the migrating store, it opens the fixed database read-only and
  verifies the reserved row, 120/121 micro-USD latch, and absence of a January
  budget row. A negative test confirms an unmarked SQLite file is not migrated.
  The cold process then denies January without a pause flag, actual amount, or
  in-memory state passed from the parent.
- A second offline fault case makes both the reservation update and fallback
  latch write fail. It checks that the process-local guard denies further work
  and the returned error does not claim restart protection.

## Changed files

- `pkg/ai/budget_store.go`
- `pkg/ai/unsettled_known_overrun_test.go`
- `docs/specs/AI-Known-Overrun-Cold-Start-Latch.md`

## Verification evidence

The pre-fix B02 subprocess regression failed as expected: a fresh January
request was admitted (`error=<nil>`) after the reservation-marker write failed.
After the atomic latch write and child-fixture hardening, the focused selector
passed (exit 0) in one package on the host's cached Go 1.26.8 toolchain, with
module downloads and checksum lookup disabled:

```sh
GOTOOLCHAIN=local GOENV=off GOPROXY=off GOSUMDB=off TMPDIR=/home/zack/.cache/dev-tmp/gelt-pr02-focused-tmp GOTMPDIR=/home/zack/.cache/dev-tmp/gelt-pr02-focused-tmp go test -p 2 -count=1 -run '^(TestUnsettledKnownOverrunBlocksAdmissionAcrossUTCMonthReopen|TestUnpersistedKnownOverrunBlocksColdProcess|TestUnpersistedKnownOverrunColdStartChild|TestUnpersistedKnownOverrunColdChildRejectsUnmarkedFixture|TestUnpersistedKnownOverrunLatchFailureWarnsRestart|TestKnownOverrunLatchRequiresMatchingReservation|TestAdapterKnownOverrunBeyondRateCardBoundsPausesAdmission|TestAdapterMalformedResponseKnownOverrunPausesAdmission|TestAdapterTransportErrorKnownOverrunPausesAdmission|TestAdapterReceiptWriteFailureDoesNotBypassKnownOverrunPause|TestAIBudgetOverrunBlocksFreshAndReopenedStores|TestAIBudgetOverrunPausePersistsAcrossUTCRolloverAndReopen)$' -v ./pkg/ai
```

`gofmt` and `git diff --check` also passed. The pinned Go 1.26.12 full race
suite passed once on initial candidate `0c7e10c47f77137bcd1579eda2ec4c1753c7967f`
before these review corrections; it is not evidence for this corrected head.
Exact-source PR CI must pass on the corrected head before merge. The prior
green CI run 49167437621 is likewise bound to the initial candidate, not the
corrected head.

## Limits

The latch is intentionally not cleared automatically. This slice does not
implement supervised-ledger identity, trusted reconciliation, rollback
detection, multi-process admission serialization, or handling for wholesale
database loss/replacement. If both the reservation update and latch insert fail,
only the current process can be kept paused; the error reports that limitation.
No provider calls, paid model calls, credentials, orders, daemon launch or
deployment are part of this change.
