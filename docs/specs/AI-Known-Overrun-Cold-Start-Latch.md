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
  updating the reservation row fails, it verifies the original reservation and
  writes the overrun amounts to the separate latch table. A successful latch
  write returns an error that preserves the failed update while distinguishing
  the durable global fence. If both writes fail, the error states that restart
  denial cannot be guaranteed.
- Every reservation transaction checks durable overrun latches before
  admission. A latch blocks new months as well as the reservation month; the
  transaction rolls back the attempted month row.
- The B02 regression uses a fixed synthetic subprocess. It receives only a
  database path and fixed helper mode, then verifies a fresh process denies a
  January reservation without a pause flag, actual amount or in-memory state
  passed from the parent. The child also checks the retained 120/121 micro-USD
  latch and absence of a January ledger row.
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
After implementation, this focused selector passed (exit 0) in one package on
the host's cached Go 1.26.8 toolchain, with module downloads and checksum lookup
disabled:

```sh
GOTOOLCHAIN=local GOENV=off GOPROXY=off GOSUMDB=off TMPDIR=/home/zack/.cache/dev-tmp/gelt-pr02-focused-tmp GOTMPDIR=/home/zack/.cache/dev-tmp/gelt-pr02-focused-tmp go test -p 2 -count=1 -run '^(TestUnsettledKnownOverrunBlocksAdmissionAcrossUTCMonthReopen|TestUnpersistedKnownOverrunBlocksColdProcess|TestUnpersistedKnownOverrunLatchFailureWarnsRestart|TestAdapterKnownOverrunBeyondRateCardBoundsPausesAdmission|TestAdapterMalformedResponseKnownOverrunPausesAdmission|TestAdapterTransportErrorKnownOverrunPausesAdmission|TestAdapterReceiptWriteFailureDoesNotBypassKnownOverrunPause|TestAIBudgetOverrunBlocksFreshAndReopenedStores|TestAIBudgetOverrunPausePersistsAcrossUTCRolloverAndReopen)$' -v ./pkg/ai
```

`gofmt` and `git diff --check` also passed. No full, race, multi-package suite
or heavy local build was run; the shared full-suite slot is reserved for
Mission Control. Exact-source PR CI must run the repository's pinned Go
1.26.12 full gates before merge.

## Limits

The latch is intentionally not cleared automatically. This slice does not
implement supervised-ledger identity, trusted reconciliation, rollback
detection, multi-process admission serialization, or handling for wholesale
database loss/replacement. If both the reservation update and latch insert fail,
only the current process can be kept paused; the error reports that limitation.
No provider calls, paid model calls, credentials, orders, daemon launch or
deployment are part of this change.
