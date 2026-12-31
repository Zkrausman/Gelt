---
ticket: FLEET-913
issue: https://github.com/Zkrausman/Gelt/issues/825
base: 2d93e3dbce2a9e01d395097847897de90e1f7183
scope: Tier 1 offline M6-A screen
batch_width: 4
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_materialized: false
---

# Batch 51 · Idle cash in 0–3 month Treasury ETFs

## Fixed comparison

Compare 0% cash with BIL and SGOV after five consecutive idle ETF
decisions and a minimum ten-session hold, plus BIL after ten with a
twenty-session hold. No selection or optimization. Count no winner or
a veto on completed closes. A core signal resets the count even during
a hold. Fill at the current open, including on the fifth or tenth such
decision. A closed ETF market neither advances the clock nor trades.

Start each account at $500 with $50 reserved and two $225 books.
Score 251 ETF opens in 2022. The normally idle crypto budget can park
separately under the same ETF rule. No 2022 coin data enter. Restart
for each venue on 2023-03-05 through 2025-09-10 UTC, 921 daily opens
including 632 ETF sessions. Only the ETF book parks in Train+Val.
Use the [frozen capped core](FLEET-810.md) with its original ranking,
SPY veto, signed variance, VolCap and independent 20-day sizing control.
Keep the parked lot intact during resizes. Require enough sessions to
complete a new hold by the terminal liquidation. Charge ETF and crypto
sides 5 and 25 bp multiplied by 1, 2 or 3. Gross buys must meet $100
and $150 respectively. Use adjusted bill opens without additional yield.

All four rules latch at or below $425 or 85% of peak. The frozen cash
control records the post-cost mark and liquidates on the next available
open, even after a rebound. The three carry arms check opening and
projected post-fee equity, discard proposed trades on a breach and
liquidate immediately, overriding any hold. A closed market flattens
at reopening. The $10 minimum sale still applies.

Count one trip per full bill exit per book. Report account drawdown as
a positive depth, net change against the matched control in percentage
points, and idle cash including reserve divided by equity using sums of
post-fee marks.
Calmar uses one year or 921/365 years and the existing 30-place annual
growth calculation. Zero drawdown gives null. Decimal displays use
18 places in JSON and six in Markdown. The exact map preserves numerator
and denominator strings where accounting metrics require more precision.

## Reproduction

Use only the three authenticated calendar-first exports from
[FLEET-809](FLEET-809.md#reproduction-and-verification) and the private
[FLEET-912](FLEET-912.md) bill directory. The normalized SIP manifest
SHA-256 is `06fd9d3d026a09182eef3c055311526c27a8257ce276f29d09f6154225260e96`.
Check all seven M6 audit conditions for that dataset. Both symbols must
share the full adjusted daily provenance and every pinned NYSE session
from 2020-07-27 to 2025-09-10. Earlier sessions supply history only.
Reject any gap, changed hash, corrupt bar or timestamp at or beyond
1757548800. Test fixtures use only synthetic sources in private staging.

```sh
"$work/gelt-qualify" -tbill-carry-screen \
  -tbill-tape "$HOME/.local/share/gelt-datalake/trainval-tbill-etf-2-1d" \
  -etf-tape "$work"/macro-*.json \
  -coinbase-crypto-tape "$work"/coinbase-*.json \
  -alpaca-crypto-tape "$work"/alpaca-*.json
```

Add `-markdown` for the table. A completed screen exits 0. Invalid
arguments, inputs, accounting or output exit 2. No broker, credentials,
orders, holdout reads, paid calls or activation.

## Files and evidence

- `internal/barbell500/tbill_carry.go` and `tbill_carry_test.go` cover
  the reader, accounting and four rules.
- `cmd/gelt-qualify/main.go`, `main_test.go`, `tbill_carry_cmd.go` and
  `tbill_carry_cmd_test.go` cover dispatch, receipts and CLI tests.
  Only the first argument selects the carry screen. Dossier directories
  named `-tbill-tape` or `-tbill-carry-screen` remain valid.
- This spec, [table](../research/batch51-tbill-carry.md),
  [JSON](../research/batch51-tbill-carry.json) and
  [ledger](../research/HYPOTHESIS_LEDGER.md) record the experiment.

All seven FLEET-920 checks passed for the bill dataset. The three
calendar-first files matched the Batch 39 pins. The compiled CLI emitted
36 rows (61,252 bytes including LF, SHA-256
`ff6f67ef6f57edcef513e428293778355a4727a30abc05891899eaa369fc5fb2`).
Independent Python Fraction comparisons reproduced all nine Batch 40
controls exactly for net, drawdown and idle percentage and checked every
paired net change. Decimal annualizations at precision 100 agreed with
all reported Calmar ratios within 1e-18. These are historical Train+Val
and stress results only. No new strategy passed qualification.

None of the nine historical controls tripped a breaker. To distinguish
the two exit rules, `TestTBillFrozenControlGapAndRebound` buys GLD at
$25 with a $225 budget and 5 bp per side. At the $15 open the control
marks the loss and stays invested. It exits at the $20 rebound for
$454.82 in account equity. Each carry arm exits at $15 for $409.87.
The test compares exact equity before rounding and checks that the
following $25 open cannot restart trading.
