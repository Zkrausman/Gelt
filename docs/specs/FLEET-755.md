---
ticket: FLEET-755
title: Use NYSE sessions for ETF freshness
base: 61cbce0d74134f0c8f0eda662991ad0a669f59ac
scope: Offline health checks and synthetic receipts
tier3_locked: true
route: ROUTE_SHADOW_ONLY
activation: false
---

`ops/fleet/healthcheck.py` now rolls the 22:05 UTC deadline back over
weekends and NYSE closures. Good Friday uses Gregorian computus. Fixed
holidays use the observed weekday, with Friday open before a Saturday
New Year. The rules include Juneteenth from 2022 and the January 9, 2025
closure documented in [FLEET-670](FLEET-670.md). Future exceptional
closures require review. Early closes still require the usual publication.
The barbell calendar and receipt validation are unchanged.

`ops/fleet/test_barbell_healthcheck.py` reproduces ten false stale results
on the previous implementation. The new tests compare every day in the
pinned 2025–2027 calendar and exercise the deadline on both sides. In
`--all-clocks`, a December 24, 2026 receipt remains current through
Christmas weekend and goes stale at 22:05 UTC on Monday, December 28.
Missing the December 24 session still fails during Christmas.

All 58 tests in the two healthcheck modules and the compiled fleet ops
drill passed. Focused race tests passed for ETF shadow and archcheck.
No external calendar, broker activity or service changes.
