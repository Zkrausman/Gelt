---
ticket: FLEET-764
title: Reconcile rounded barbell receipts with exact breaker history
base: 3b20aa1022f1b51ff6dc5f8267cebaae013e0a5f
scope: Offline forward receipt checks and synthetic fixtures
tier3_locked: true
route: ROUTE_SHADOW_ONLY
activation: false
---

`ops/fleet/healthcheck.py` allows half a cent and half a millionth of a
percentage point for display rounding. The validated worst episode decides
the latch, including after recovery. Peaks start at $500, so equity at or
below $425 always implies at least 15% drawdown. A final-day trough must
round to the reported equity, with half-cent ties up. Receipts without episodes
keep the existing strict checks. Replay thresholds are unchanged.

`ops/fleet/test_barbell_healthcheck.py` exercises both states at identical
displays of $425.00 and 15.000000% through `--all-clocks`. From $500,
a $425 trough requires a halt and $425.000001 requires active. Tests also
cover adjacent display values, a higher peak and a recovered breach.

Both healthcheck modules passed all 61 tests. Six disposable
`--barbell-published` CLI cases passed with a fixed clock, covering both
states at $424.999999, $425 and $425.000001. No host services or broker calls.
