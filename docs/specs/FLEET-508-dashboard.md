---
ticket: FLEET-508
scope: Shadow dashboard display
activation: false
---

# Recurring shadow P&L

`pkg/server/server.go` projects only `total_pnl_usd` to a JSON number
for the dashboard. `pkg/server/web/static/app.js` displays signed dollars
and clears unavailable P&L to `--`. Journal values and calculations stay exact.

`go test -v ./pkg/server -run TestDashboardRecurringShadowPnL` exercises
the real route in memory with a temporary journal in `pkg/server/shadow_test.go`.
Buying $50 at $3 and closing at $4 or $2 retains 50/3 or -50/3 in performance.
Running the actual `fetchShadow` function offline in Node with those responses
changed both `-$NaN` results to `+$16.67` and `-$16.67`. Zero displayed
`+$0.00` and a synthetic null displayed `--`.
