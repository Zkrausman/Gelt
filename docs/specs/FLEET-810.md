---
ticket: FLEET-810
issue: 632
base: ccead4840fd1b136949871436763d961846f2607
scope: Tier 1 offline SHY carry screen
batch_width: 4
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_materialized: false
---

# Batch 40 preregistration

Does SHY improve net return over 0% cash when capped core leaves the
ETF book empty? Freeze four rules before accessing prices.

| Rule | Consecutive empty ETF decisions needed to park |
|---|---:|
| `idle_cash_0pct` | Never |
| `shy_on_veto_immediate` | 1 |
| `shy_on_veto_confirm_3d` | 3 |
| `shy_on_veto_confirm_5d` | 5 |

Rank the original six-fund universe with frozen LowVol 120/20. SPY is
the benchmark. A QQQ, SMH or XLE winner requires SPY strictly above its
200-session mean. Count a veto or no positive winner using only completed
closes. At the next ETF open, park on reaching the count. A valid core
signal resets the count and replaces SHY at that open. Market closures
carry the mark without counting. A failed core fill is not a veto.

Use the adjusted SHY opens as total return. No separate distribution
or interest credit. Start each $500 account with two $225 books and $50
reserved. Keep the independent core-only sizing control, 20-day InvVol,
high-water resizing, $225 ETF budget ceiling and idle surplus rules.
Positions can appreciate. Pay 5 bp on each ETF side including SHY and
25 bp on each crypto side times the tier. Require gross entries of $100
and $150 respectively after funding fees. Count a round trip on full
exit. Attribute resizes at the same per-side rate. Fail on sales below $10.

Latch at equity ≤ $425 or drawdown ≥ 15% including the initial peak.
While parked, a gap through the limit cancels reentry and liquidates at
that open. Preview the post-cost book before parking or continuing SHY.
If it would breach, latch and flatten instead. Closed books exit on
reopening. Retain the frozen core's post-cost latch elsewhere. Liquidate
at the last open. No restart within a window.

Reset for the 251 ETF opens in 2022 with crypto idle, then for each
venue's 921 UTC opens from 2023-03-05 through 2025-09-10. Retain the
BTC signed variance gate (28) and VolCap 55/20. Use 1×, 2× and 3×.
Earlier closes only warm up the indicators. Reject every timestamp
at or beyond 1757548800. No access to the permanently retired window.

Follow Batch 38 for net, peak drawdown, equity-weighted cash including
reserve and Calmar (compound annual return divided by drawdown, null
at zero drawdown). Use one year or 921/365 years, with the fractional
root isolated to 30 places. Subtract paired values before display.
No selection, tuning, qualification, deployment or spending.

## Files

- `internal/barbell500/shy_carry.go` and `shy_carry_test.go` implement
  the fixed replay and check parity, timing, floor, fees and breakers.
- `cmd/gelt-qualify/main.go`, `shy_carry.go` and `shy_carry_test.go`
  wire the screen and exercise synthetic acceptance and refusals.
- This spec, `docs/research/batch40-shy-carry.{md,json}` and
  `docs/research/HYPOTHESIS_LEDGER.md` record the protocol and results.
