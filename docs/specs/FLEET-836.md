---
ticket: FLEET-836
issue: 683
base: 17822286d69cc8ebece2fc1f15f8223562d54616
scope: Tier 1 offline Batch 45 ETF entry veto and ledger sync
batch_width: 4
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_materialized: false
---

# Batch 45 preregistration

Does avoiding entries into choppy ETF paths improve net returns without
increasing drawdown? Freeze exactly four rules before accessing prices.
Use the [Batch 41 daily control](FLEET-813.md) unchanged and compare it
with minimum ER(20) of 0.20, 0.25 and 0.30. No additional trials.

For open i use only the candidate's 21 completed daily closes i−21
through i−1. Divide the absolute endpoint difference by the sum of the
20 absolute consecutive differences. A flat path gives zero. Compare
exact money.Decimal values, admitting equality. Apply after daily
LowVol selection and the immediate SPY defense. QQQ, SMH and XLE
require SPY strictly above its 200-close mean. Empty targets exit.
Test only new entries or direct rotations. Failure sells any incumbent
and parks in 0% cash. Reconsider daily from actual holdings. Do not
test continuing positions or resizes. Count each blocked candidate
open, excluding terminal liquidation and breaker overrides.

Use the three [calendar-first exports](FLEET-809.md#reproduction-and-verification)
from Batch 11 inputs() exclusively. Require private single-link files,
all three authenticated calendars before price decoding, full pins and
all timestamps below 1757548800. Score calendar 2022 with $225 ETF
and $275 idle. Both crypto series begin 2023-03-05. Reset separately
for Coinbase and Alpaca from that date through 2025-09-10 inclusive.
Earlier closes supply warmup only. No overlapping data sources.

Each account starts at $500, with $50 reserved. Preserve capped InvVol
20, $225 ETF ceiling, BTC signed variance 28 and VolCap 55/20. Use
the same ETF target in the account and its sizing control. Multiply
ETF/crypto costs of 5/25 bp per side by 1, 2 and 3. Preserve minimum
orders and latch at $425 or 15% peak drawdown including fees. Flatten
at the first available open without reentry. Require control parity
against the frozen bear and combined replays, including costs and halts.

Net = (final / 500 − 1) × 100. Maximum DD measures peak loss from
whole-account marks including initial capital. Calmar divides annual
compound return by fractional maximum DD, null at zero DD. Use the
existing one-year bear and 921/365-year combined convention with
30-place growth root. Count ETF changes including cash and direct
rotations separately. Include resizing in ETF fees. Report exact
matched deltas. Compare signs of net and DD deltas between venues at
each threshold and cost. Ties agree only with ties. Shared ETF history
and repeated costs cannot establish independence. No qualification,
promotion, execution, selection or extrapolation.

## Files and reproduction

- `internal/barbell500/efficiency_veto.go` and `efficiency_veto_test.go`
  implement the rule, matched replay and synthetic checks.
- `cmd/gelt-qualify/main.go`, `batch45_cmd.go` and `batch45_cmd_test.go`
  wire and test the isolated CLI and both renderings.
- `docs/research/batch45-efficiency-veto.{json,md}` and
  `docs/research/HYPOTHESIS_LEDGER.md` record results and decisions.
- `docs/specs/FLEET-836.md` records protocol and evidence.

Use the three SHA-named staged files in the linked export procedure.
Run once per output, appending `-markdown` for the summary.

```sh
go run ./cmd/gelt-qualify -batch45-efficiency-veto \
  -etf-tape "$macro" -coinbase-crypto-tape "$coinbase" \
  -alpaca-crypto-tape "$alpaca"
```
