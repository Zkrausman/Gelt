---
ticket: FLEET-878
issue: 763
base: 779ab0698547590fae6fc938d995a9b6af15284f
tier: 1
evidence: synthetic
route: ROUTE_SHADOW_ONLY
tier3_locked: true
qualification: NOT_QUALIFIED
---

# Execution starvation in synthetic lifecycle routing

## Evidence and thresholds

The optional lifecycle `execution` object is bound to a strategy, digest
and completed UTC daily replay bar by the existing evidence reader.
[Multi-sleeve fixtures](FLEET-801.md) can append `lead_execution` and
`bench_execution` in that order after any risk reasons on each bar.
A bench observation requires an admitted bench. Each array element counts
as one completed session. Existing fixtures without these fields retain
their original routing. Supply either a spread deferral or a settled cycle.

```json
{"wide_spread_deferred":true}
```

```json
{"intended_notional_usd":"225.00","unfinished_notional_usd":"50.00","exposure_completion_bps":"7777.78"}
```

Dollar amounts and completion are nonnegative fixed-point strings up to
64 characters. Intended dollars must be positive and unfinished dollars
cannot exceed them. Require exact completion or the two-place display
from [the confirmed-cycle audit](FLEET-866.md). Compare the exact
`money.Decimal` ratio before rounding. More than 20% unfinished means
less than 8,000 bps complete. Exactly 8,000 passes. A displayed 8,000.00
can still hide a sub-cent breach. A deferral has no price observation.
Neither type contributes to the existing 10 bps slippage test.

## Transitions

- Count wide-spread deferrals and below-threshold fills together per
  strategy. One impaired session gives `EXECUTION_WATCH` when the other
  evidence is sufficient. Missing prices leave price drift unmeasured.
  The second
  consecutive impairment gives `EXECUTION_STARVATION`. The count
  saturates at two. A good session breaks the streak.
- Demote a funded strategy and `FLATTEN_TO_ZERO` on the triggering bar.
  The two lead legs share one exit. Leave other holdings and proceeds
  alone. An account mark at or below $425 latches the halt and flattens
  all funded strategies immediately. Existing risk decisions, including
  actual price drift, take precedence over starvation. Preserve the $50
  reserve, 0.000207247 owner BTC outside equity and the Tier 3 lock.
- After enrollment, missing observations break both streaks. Stale
  lifecycle evidence and nonconsecutive dates earn no carryover. A
  retry cannot count as another session. Native receipts use the policy's
  existing clean-bar cooldown and return only to shadow. The multi-sleeve
  audit requires two consecutive clean observations. An impairment during
  recovery resets credit. Completion never reopens or resizes a position.
- A stale or missing execution observation on a same-bar retry revokes
  the streak in the checkpoint for that strategy and receipt. A valid
  retry cannot restore it. The original receipt stays unchanged. The
  next impaired session starts a new watch and replaces the reset.
- Router input cannot assert the starvation reason, counters or cooldown.
  Invalid evidence rejects the replay without emitting partial allocations.

## Verification commands

```sh
go test -race ./internal/router/... ./internal/lifecycle/... ./cmd/gelt-lifecycle/... ./test/archcheck/...
python3 scripts/diff_guard.py "$(git merge-base origin/master HEAD)" HEAD
```

Both `-verify-multi-sleeve` and [`-sequence-audit`](FLEET-849.md) add
`execution_audit` alongside the existing results. The former exercises
four distinct paths. For the latter, seed modulo four selects lead or
bench first and a surviving-sleeve FAST_BREAK or exact account breaker
during cooldown. Each distinct path runs once per invocation. Counts
include repeated paths. The original oracle counts stay separate.

All 13 focused tests passed with the race detector. The slowest took
0.87 seconds. The four complete race suites passed with two build workers.

```text
ok  gelt/internal/router     9.577s
ok  gelt/internal/lifecycle  18.291s
ok  gelt/cmd/gelt-lifecycle  10.620s
ok  gelt/test/archcheck      6.126s
```

Both verification and the sequence audit with `--seed=849 --count=4`
returned this fragment with `tier3_locked` set to true.

```json
{"execution_audit":{"reason_code":"EXECUTION_STARVATION","starvation_exits":4,"cooldowns_completed":2,"breaker_exits":2,"risk_exits":2}}
```

## Files

- `internal/lifecycle/execution_starvation.go`, `input.go`, `decision.go`
  and their tests implement and check the evidence, streak and receipt rules.
- `internal/lifecycle/run.go` persists receipt-bound retry resets, covered
  by `TestExecutionWatchRetryReset` in `decision_test.go`.
- `internal/router/barbell_multisleeve.go` and its tests cover isolated exits,
  safety precedence and the audit paths.
- `cmd/gelt-lifecycle/main.go`, `route_multi.go` and `route_multi_test.go`
  wire and test the three commands. This spec records the evidence.
