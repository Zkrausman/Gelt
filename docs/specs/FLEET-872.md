---
ticket: FLEET-872
issue: 753
title: Five-session offline restart and journal parity
scope: Linux synthetic tests and evidence only
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_accessed: false
---

## Scope and files

- `test/shadow_e2e/barbell_crash_recovery_e2e_test.go` exercises the existing lock,
  shadow journal, forward replay and offline Paper latch.
- `docs/specs/FLEET-872.md` records scenarios and evidence.

No production changes. All writes use disposable test directories. The test
makes no broker requests, submits no orders and reads no credentials. Its
five-second budget includes synthetic setup, child execution and both replays.

## Interrupted writer

The test runs the short-window BTC and ETH shadow manifests on eight synthetic
daily buckets under a virtual clock. A child holds the runner lock on a private
fixture and the independent lock on its replay directory. It writes its PID
as diagnostic data and leaves four complete BTC records,
half the first fill record and a partial snapshot stage, then exits without
unlocking. A second descriptor checks file exclusivity. While the child still
holds the directory lock, shadow replay must return EWOULDBLOCK and
leave the torn bytes untouched. The
parent waits for that exact child and reacquires the same inode. The kernel
releases the lock on exit. No process lookup, signalling or lock deletion
is involved.

On two restarts, compare both ledgers, snapshots, source pin and export
byte for byte with uninterrupted replay. The stale stage must disappear.
Committing the damaged row with a newline must instead halt BTC, preserve
the damaged bytes and leave ETH current. This models interrupted file writes
and process exit, without claiming physical power-loss durability.

## Off-hours Paper latch

The same eight buckets span five NYSE closes on June 27, June 30 and
July 1–3, 2025. Each prefix includes synthetic warmup. Rebuild the inverse
volatility book in process, encode its result as a Paper input fixture and
repeat from inception. Compare receipts and plans byte for byte. Only the
Paper latch carries forward between frozen account snapshots.

Saturday at $425.01 stays clear. Sunday at exactly $425.00 latches the
account breaker. A fresh plan at $500 would resume, while the persisted
trigger must remain byte-identical through the rebound, July 3 early close,
July 4 holiday and Saturday. GLD exits stay deferred with NYSE_CLOSED.
The shadow book stays active, so it cannot mask loss of the account latch.

The flat BTC sleeve holds exactly 0.000207247 BTC of owner inventory.
Neither that inventory nor the $50 reserve funds a trade. Reconciliation
rejects a shortfall of 0.000000001 BTC and the same amount of undeclared
surplus. The empty response script has no transport work. Every intent
must be deferred and every order field absent.

## Verification

Linux, Go 1.26.12, GOMAXPROCS=2. The focused command
`go test -race -p 2 -count=3 -v -run '^TestBarbellCrashRecovery$' ./test/shadow_e2e`
passed all three runs before the directory lock correction. Elapsed times including fixtures were 1.243 s,
1.136 s and 1.311 s. The expected `invalid ledger` log comes from the
newline-terminated corruption control. Package output was
`ok gelt/test/shadow_e2e 4.719s` for all three runs together.
