---
type: Specification
title: FLEET-480 keyless BTC and ETH paper runner core
created: 2026-12-16
status: implementation-candidate
execution_enabled: false
---

# FLEET-480 keyless crypto replay

Base `c4c9bf8f6d038d871706d0dbc578fbfe87c6a746`. This Linux implementation
covers one decision to record a synthetic pair of closes. It cannot decide
to buy or sell. It adds no command, strategy, operator mode or service.

## One cycle

The package-private runner uses the existing paper-account snapshot and
[crypto window](FLEET-459.md#crypto) types. Only the test package supplies
the mock reads, clock, private paper state and disposable SQLite fixture.
No credential or endpoint is passed to a transport. The mode must be
`paper` and the origin must pass the existing exact Alpaca paper allowlist.
The fictional account must match the control and checkpoint. It must be
active, denominated in USD and unblocked, with positive equity. The replay
also supplies the observation time and explicit assertions that the account
is flat and reconciled. These do not establish any broker state.

The runner freezes the most recent completed five-minute UTC interval at
the first clock read. It requests one bar each in BTC/USD then ETH/USD
order. Both must independently pass `shadow.ObserveCryptoBars`, refer to
the same interval and be available by collection. Both closes retain their
decimal strings. A new interval, clock reversal, missing input or expired
evidence withholds the entire decision. The replay supplies a positive age
limit no longer than five minutes. The final check applies it inclusively
to bar end, account, control and budget evidence after lock acquisition.
There is no options entitlement, session-calendar or OPRA dependency.

## Interruption and admission

1. Read the [M18 control](M18-Paper-Only-Shadow-Runner.md) before collecting
   inputs and again under the process lock. Only the exact writer encoding
   and an explicit clear operator latch qualify. Reject a changed timestamp,
   identity mismatch, pending reconciliation, lockout or breaker. A stop can
   latch during the reads and needs neither quote nor budget availability.
   Once the lock is held, publication and stop are serialized. A failed stop
   returns an error. No reset, cancellation or automatic clearance is offered.
2. Check the scratch identity and run [FLEET-466 recovery](Offline-OpenAI-Advisory-Budget-Boundary.md#fleet-466-same-month-recovery-for-the-shared-ai-budget-2026-12-14)
   before considering a repeated slot. The replay selects a consumed ID
   with a held reservation, a matching usage receipt, valid timestamps
   and no prior settlement marker. It uses the existing `reconcileAIUsage`
   transaction. Settlement can succeed even when admission fails. Missing
   receipts, holds, classified timeouts, pending permits, inconsistent
   totals, mismatched settlement evidence and pauses block admission.
3. Under the budget guard and SQLite writer lock, require exactly one UTC month
   aggregate. Require a text month, ordered timestamps and a bound receipt
   for every reservation. Subtract every verified amount from the reported
   total and require zero remaining. Require complete synthetic coverage for
   the same scope and month including enforcement lag. Spent plus the proposed
   maximum must fit the $90 local cutoff. Add outside liabilities and require
   the total to fit the supplied ceiling of at most $100. Use subtraction in
   integer micro-USD. An exact fit qualifies. This neither reserves funds
   nor verifies real billing or a provider limit.
4. One conditional update advances a single checkpoint only for a strictly
   later UTC slot. Its key excludes market revisions and read times. Both closes
   commit together before the caller receives a synthetic observation.
   A competing reader, lost acknowledgement or later replay cannot repeat
   the committed decision. A failed write withholds the result. The checkpoint
   retains only the most recent pair, with no implied fill or performance.

Each admission scans the fixture history. The replay assumes the same
intact private directory, control and SQLite database, working filesystem
locks and cooperating writers. Recovery cannot recreate missing state,
authenticate external inputs, detect a whole fixture rollback or roll over
to a different month. Ordinary budget migration does not create the
synthetic checkpoint. The
[Stage 1 target](FLEET-477.md) and its separate campaign ledger are untouched.

## Changed files

| File | Responsibility |
| --- | --- |
| `pkg/ai/crypto_runner.go` | Pair validation, account checks and operator stop |
| `pkg/ai/crypto_budget.go` | Recovery, synthetic cap checks and atomic checkpoint |
| `pkg/shadow/paper_runner_control.go` | Canonical replay reader alongside the unchanged options decoding policy |
| `pkg/ai/crypto_runner_test.go` | Synthetic reads, clock, slot and rejection cases |
| `pkg/ai/crypto_restart_test.go` | Process interruption, settlement corruption, lockout and limit cases |
| `pkg/ai/responses_boundary_test.go` | Fixed crypto scenarios in the existing marked child fixture |
| `docs/specs/FLEET-480.md` | Scope, procedure and completion evidence |

## Focused verification

From the checkout root on Linux with Go 1.26.12, credentials absent, offline
modules and private disk scratch, run these checks serially.

```sh
go test -race -p 2 -parallel 1 -count=1 -run '^Test(CryptoRunner|BudgetStoreExportsOnlyClose|AIBudgetSameMonthRecovery|AIBudgetRestartConsistency|MarketSpotEvidence|MarketReceiptsAreIndependentSnapshots|PaperRunnerControl|WithPaperRunnerLockSerializesStores)' ./pkg/ai ./pkg/shadow
go vet -p 2 ./pkg/ai ./pkg/shadow
golangci-lint run --new-from-rev=c4c9bf8f6d038d871706d0dbc578fbfe87c6a746 --concurrency 2 ./pkg/ai ./pkg/shadow
git diff --check c4c9bf8f6d038d871706d0dbc578fbfe87c6a746
```

An isolated trace can use the race-enabled `pkg/ai` test binary with
`-test.run '^Test(CryptoRunner|BudgetStoreExportsOnlyClose)'`, one worker
and one repetition. Trace descendants as well as the parent in an empty
credential environment and an isolated network namespace. Check network
syscalls and file opens. The two child readers wait mid-cycle. The winner
exits abruptly after the checkpoint commits. Require one winner, one
refusal and another refusal after reopening.

## Completion evidence

The first independent functional and adversarial reviews found that JSON
`null` could make a required control flag look clear and that a settled
aggregate could outlive its receipt. Regression tests reproduced both
failures. The replay now checks the exact control encoding twice, rejects
a typed nil transport and verifies the full set of receipt bindings.
Follow-up regressions reproduced stray monthly holds, future usage,
a contradictory settlement marker, a binary month hidden from the SQL
sum, a sub-nanosecond timestamp and an all-zero account ID. The corrections
keep ambiguous receipts held, require canonical UTC timestamps and reject
inconsistent totals and identities.

Independent functional and adversarial reviewers reported no blocker or
high-severity findings on the corrected six-file tree
`93b7724b78a47bf2e8b2aa8b1b1e183e7aa12bb1`. On that tree the isolated
race trace passed 89 named tests and subtests. It included a synthetic
two-micro-USD settlement, abrupt child exits, one winner for a contested
slot, a durable mid-read stop and rejection one micro-USD above each
ceiling. No socket attempts or `.env` opens were observed. Focused race
checks of the underlying recovery, observation and control paths, focused
vet, patch lint and diff checks passed.

The complete specification and commit require fresh review. Full Linux CI
and designated Astra review are separate exact-source gates. No heavy
local suite was scheduled. This evidence grants no feed entitlement,
billing assurance, actual provisioning, order capability or soak acceptance.
FLEET-458 remains owner-only. FLEET-460 and the FLEET-467 activation gate
remain separate. Tier 3 stays locked.
