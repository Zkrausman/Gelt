---
ticket: FLEET-813
issue: 639
base: 3eb08ce78d71f518a310c30180f9896a8479bbb0
scope: Tier 1 offline Batch 41 ETF cadence and Batch 39 attribution
batch_width: 4
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_materialized: false
---

# Batch 41 preregistration

Can a fixed calendar reduce ETF switching costs while preserving net
return in both regimes? Freeze four rules before price access. Keep the
frozen LowVol capped core with 0% cash and no other strategy changes.

| Rule | Permitted ETF-to-ETF rotation opens |
|---|---|
| `daily_baseline` | Every open |
| `mon_weekly` | First NYSE session of the ISO week |
| `wed_weekly` | First session on or after Wednesday in the ISO week |
| `fri_weekly` | Last NYSE session of the ISO week |

Use the authenticated NYSE session dates, including holiday-shortened
weeks. Only dates determine the schedule. Rank on completed closes each
day and execute at the next open. Recompute the winner at each decision.
An entry from cash is allowed daily. Exit to cash immediately for an
empty or vetoed winner. QQQ, SMH and XLE require SPY strictly above
its 200-session mean. A vetoed incumbent cannot wait for a rotation.
If today disallows rotation, exit to cash and reconsider from flat at
the next open. The terminal open always liquidates.

Start $500 per rule, cost and window. Keep $50 reserved and initially
$225 per sleeve, the $225 ETF ceiling, InvVol 20 high-water sizing,
signed variance 28 and VolCap 55/20. Use the same ETF decision for
the traded account and its equal-budget sizing control. Require $100
gross per ETF buy and $150 per crypto buy after funding fees. Charge
5 and 25 bp per side respectively times 1, 2 or 3. Reject sales below
$10. Carry closed marks. Latch at equity ≤ $425 or drawdown ≥ 15%
from peak including initial capital. Flatten at that open, or at the
first available open for a closed sleeve. If projected fees would
breach, replace the proposed trades with liquidation. No reentry.
Require exact daily parity with frozen capped core before publication.
If immediate safety changes that control, refuse the comparison.

Use calendar 2022 with earlier closes for warmup only and crypto idle.
Reset for 2023-03-05 through 2025-09-10 on each venue. Reject every
timestamp ≥ 1757548800. Use the three [Batch 39 calendar-first
exports](FLEET-809.md#reproduction-and-verification) only. No other
market inputs, overrides, optimization, promotion or execution.

Count every ETF holding change including cash as a switch. Rotations
exclude cash. Sum ETF fees including resizes. Compute net and drawdown
on whole-account marks. Use Batch 38 Calmar, annual compound return
over maximum drawdown, null at zero DD, one year or 921/365 years and
30-place fractional growth. Subtract exact matched values before display.
Trace only the existing Batch 39 2× bear baseline and five-session hold
for attribution. Reconcile each closed lot's adjusted opens, both fees
and net P&L to its account. This adds no new screen rule.

## Files

- `internal/barbell500/weekly_cadence.go` and `weekly_cadence_test.go`
  implement and verify scheduling, safety, parity and attribution.
- `cmd/gelt-qualify/main.go`, `weekly_cadence.go` and its test wire
  the private three-tape CLI and reject malformed or unsafe requests.
- This spec, `docs/research/batch41-weekly-cadence.{md,json}` and
  `docs/research/HYPOTHESIS_LEDGER.md` preserve protocol and evidence.
