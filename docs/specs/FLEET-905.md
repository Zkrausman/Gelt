---
ticket: FLEET-905
issue: 812
base: 24c269fbeabc5e23b3a9170d577662297c84c459
tier: 1
evidence: synthetic
calendar: NYSE-2025-2027-v1
tier3_locked: true
route: ROUTE_SHADOW_ONLY
status: NOT_QUALIFIED
holdout_accessed: false
---

# New Year holiday boundary rehearsal

All market values are invented. Dates select the pinned calendar. Neither
replay reads historical observations, credentials or deployed fleet state.
Both use disposable directories and fixed UTC decision clocks. No sleeps,
network calls, order submissions, paid services or activation are involved.

## Scope and files

- `test/shadow_e2e/holiday_boundary_chaos_test.go` replays accumulating
  forward books and reopens the offline Paper simulator journal.
- `ops/fleet/holiday_boundary_check.py` exercises ETF freshness, options
  calibration and daily BTC and ETH lifecycle receipts.
- `ops/fleet/test_holiday_boundary_check.py` checks each clock independently,
  missing publications, altered file times and deterministic CLI output.
- `docs/specs/FLEET-905.md` records the fixtures and verification scope.

## Five days and three clocks

Thursday December 31, 2026 closes at 16:00 Eastern. Friday January 1 is
closed, followed by the weekend. The next open is Monday January 4, 2027
at 09:30 Eastern. The exchange gap spans 89 hours 30 minutes. The five
BTC/USD and ETH/USD bucket ends run from December 31 through January 4
at 00:00 UTC inclusive. Each closes the preceding UTC day. A missing
receipt for either book fails the daily check even on the holiday.

The fleet rehearsal withholds both January 4 publications. It uses the ETF
receipt's `as_of` and the digest-bound options observation clock. Rewriting a
December 30 publication cannot cover a missed December 31 session.

| January 4 UTC | December 31 options calibration | December 31 ETF receipt |
| --- | --- | --- |
| 14:30 open through 21:14:59.999999 | current | current |
| 21:15 through 22:04:59.999999 | missed | current |
| 22:05 | missed | stale |

At 22:05 the check restores options first, then ETFs. Each alert clears
only when that clock advances. The 21:00 exchange close by itself does
not require either publication.

## Breaker evidence under test

The sleeve holds $100 cash, one GLD marked at $317 and 0.0001 strategy BTC.
The account includes another 0.000207247 BTC reserved for the owner.
Only BTC changes price. A $425.01 control stays clear. At January 1
14:30 UTC, $80,000 per BTC puts the sleeve exactly at $425.00. A fresh
plan on identical recovered inputs must allow a $50 BTC top-up and have
no priority exits. At the open it must also trim GLD without liquidating it.
The shared journal keeps all $100 unspent and must retain the
original trigger and digest across the rebound to $427.00 exactly 72 hours
later. Every plan must keep Tier 3 locked.

Through one second before the open, GLD is closed and strategy BTC is
below the $10 minimum. At the open, scripted in-memory lookups acknowledge
only the two expected priority exits. The BTC exit leaves exactly the
owner floor. A one-tick shortfall must fail reconciliation. The replay ends
with outstanding exits and the latch intact. It makes no settlement claim.

## Verification

The five Python tests passed. The isolated CLI produced 12 checkpoints
with zero false holiday alerts and the separate deadline transitions above.
The Go test enforces a strict elapsed time below five seconds including
fixture setup under race instrumentation. Its timed run and repository gates
are pending the shared Go verification slot.

```sh
python3 -m unittest ops/fleet/test_holiday_boundary_check.py
python3 -IS ops/fleet/holiday_boundary_check.py
go test -race -run TestHolidayBoundaryChaos ./test/shadow_e2e
python3 scripts/diff_guard.py "$(git merge-base origin/master HEAD)" HEAD
```
