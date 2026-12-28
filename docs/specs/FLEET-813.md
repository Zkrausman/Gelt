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

## Reproduction and evidence

Commit `05c7cf455d796c771853448219b8b067c2fe5034` wired the CLI and
froze the rules before replay. Use Batch 11's offline `inputs()` with
the Batch 39 export procedure above. Stage only those three authenticated
files under a private `/tmp/gelt-trainval-*` directory. Each filename
is `<source>-<sha256>.json` using the receipt's `tape_sha256` pins.
All three calendars end at 1757462400. Check all calendar prefixes
before prices, then verify full file digests. Score 251 ETF opens
in 2022 and 632 ETF opens over 921 calendar days per venue.

```sh
go run ./cmd/gelt-qualify -weekly-cadence-screen \
  -etf-tape "$macro" -coinbase-crypto-tape "$coinbase" \
  -alpaca-crypto-tape "$alpaca" > "$out"
cmp "$out" docs/research/batch41-weekly-cadence.json
```

The [36-row receipt](../research/batch41-weekly-cadence.json) is 104,162
bytes with LF, SHA-256
`bd71785a2ecfb926e46ac2f267eaea805633bebdbe802e1004fac217ca3a5cd4`.
All nine daily metric vectors matched Batch 39 exactly. Independent
rational checks reproduced 252 deltas, all 36 switch and rotation
pairs, all 12 bear returns, drawdowns and fee totals, and both sets
of nine closed lots including 36 dated prices. All Calmar values agreed
with a 100-digit decimal calculation within 1e-26.

The [report and trade attribution](../research/batch41-weekly-cadence.md)
show lower ETF fees in 27/27 comparisons but lower net in 9/9 bear
comparisons. The Batch 39 delayed SMH sale and XLE purchase cost
6.192755 points. Smaller subsequent lots cost 0.241016 points.
Keep the daily control. No qualification or change to frozen test counts.

The nine focused Go tests and scoped vet passed. Synthetic cases include
ISO holidays, off-day vetoes, empty rankings, breaker and fee preemption,
dust refusal, exact cutoff and later dates on each input, a complete
36-row service replay and refusal when safety changes control parity.
