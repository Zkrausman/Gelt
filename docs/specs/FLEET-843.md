---
ticket: FLEET-843
issue: 696
base: a87e3a691ff99091ffc74697be1034ad0112fd9d
scope: Tier 1 offline Batch 47 efficiency ratio sensitivity and ledger sync
neighbors: 4
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_materialized: false
---

# Batch 47 · Does the nine-case result persist?

Keep [Batch 45](FLEET-836.md)'s capped core and ER(20) ≥ 0.20 center
frozen. Change exactly one coordinate at a time. Test ER(15) and ER(25)
at 0.20, then ER(20) at 0.15 and 0.22. Count how often each rule raises
net and lowers maximum drawdown strictly versus its matched control.
Report how many of the four repeat the center's joint improvement in
all nine cases. No further trials, ranking, selection or qualification.

At ETF open j use the candidate's N+1 closes from j−N−1 through j−1.
Compare absolute displacement to the minimum times the sum of absolute
changes in exact money.Decimal arithmetic. Admit equality, reject a flat
or incomplete path. The unchanged LowVol winner first passes the SPY
defense. SPY at or below its trailing 200-close mean vetoes QQQ, SMH
and XLE immediately. Test ER only on a new position or direct rotation.
An empty target or blocked rotation exits to 0% cash. Reconsider daily
from actual holdings. Count rejected opens excluding defense, terminal
liquidation and breaker overrides. Preserve the opening and projected
fee checks, $425 floor, 15% peak limit and latched liquidation.

Reset $500 per case. In calendar 2022 use $225 in ETFs and $275 idle.
Both crypto histories start 2023-03-05. Pair each separately with the
same ETF history through 2025-09-10 UTC. Keep $50 reserved, capped
20-day InvVol, $225 ETF ceiling, BTC signed variance 28 and VolCap
55/20 fixed. Scale ETF/crypto costs of 5/25 bp per side by 1, 2 and 3.
Require parity against the independent frozen control before reporting.

Use Batch 45 whole-account net, maximum drawdown and annualized Calmar
(null at zero drawdown), ETF switches including cash, direct rotations,
ETF fees including resizes and breaker trips. Signed distances subtract
the same window, venue and cost's center from each metric. Net and DD
differences are percentage points. Compare venue signs versus each
venue's control at each cost, matching ties only with ties. Shared ETF
history and repeated costs limit independence.

## Files and reproduction

- `internal/barbell500/efficiency_plateau.go` and `efficiency_plateau_test.go` implement the fixed replay and synthetic tests.
- `cmd/gelt-qualify/batch45_cmd.go` and `batch45_cmd_test.go` add and exercise the flag and deterministic renderers.
- `docs/research/batch47-er20-plateau.{json,md}` and `docs/research/HYPOTHESIS_LEDGER.md` record outcomes.
- `docs/specs/FLEET-843.md` records protocol and evidence.

Use only the three [calendar-first exports](FLEET-809.md#reproduction-and-verification)
from Batch 11 `inputs()`. Verify all three manifest pins before bar
access and canonical hashes before staging. The private reader verifies
names, modes, sizes and all three complete calendar prefixes before price
payloads, then verifies full hashes before decoding. Reject any timestamp
at or above 1757548800. No path fallback. Append `-markdown` for the
summary. Run the compiled command under the shared heavy-test lock.

```sh
"$work/gelt-qualify" -batch45-efficiency-veto -plateau \
  -etf-tape "$macro" -coinbase-crypto-tape "$coinbase" \
  -alpaca-crypto-tape "$alpaca"
```
