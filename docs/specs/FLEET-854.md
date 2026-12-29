---
ticket: FLEET-854
issue: 719
scope: Tier 1 offline synthetic maker and taker costs
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
synthetic: true
tier3_locked: true
owner_btc_floor: "0.000207247"
---

# Modeled maker fills and crossing costs

Run `gelt-execsim -maker-fill-model fixture.json` for JSON. Append
`--markdown` for a table with the same comparisons. The probabilities,
fill ratios and average losses below are hypothetical inputs. They supply
no observed fills, execution advice, strategy qualification or readiness.

## Complete example

```json
{
  "schema":"gelt.synthetic.maker_fill.v1","tier3_locked":true,"synthetic":true,
  "etf_fee_bps":"5","crypto_maker_fee_bps":"15","crypto_taker_fee_bps":"25",
  "flat":{"spread_bps":"4","adverse_selection_bps":"1","missed_chase_bps":"6","timeout_chase_bps":"2","fill_probability":"0.75","timeout_fill_ratio":"0.25"},
  "trending":{"spread_bps":"4","adverse_selection_bps":"1","missed_chase_bps":"13","timeout_chase_bps":"5","fill_probability":"0.5","timeout_fill_ratio":"0.2"},
  "gap_open":{"spread_bps":"10","adverse_selection_bps":"25","missed_chase_bps":"40","timeout_chase_bps":"15","fill_probability":"0.1","timeout_fill_ratio":"0"},
  "high_vol_spike":{"spread_bps":"30","adverse_selection_bps":"80","missed_chase_bps":"95","timeout_chase_bps":"50","fill_probability":"0.6","timeout_fill_ratio":"0.35"}
}
```

Use a clean local path to one UTF-8 regular file with a single link and
a `.json` suffix, up to 16 KiB. The reader refuses hidden components,
case-insensitive `holdout` substrings, symlink traversal, URLs, pipes and
devices. All keys are required exactly once, in any order. Unknown keys,
nulls, extra JSON values and fee changes fail without a report. Rates and
fractions use decimal strings with at most six significant fractional
places. Use 0–10000 bps for spreads and loss assumptions, and 0–1 for
probabilities and fill ratios. These two inputs are independent.
For example, half the quantity can always fill by timeout even if the
order never fills completely. With the flat BTC assumptions at 1x, setting
p = 0 and q = 0.5 gives 33 bps for rest and 21.5 bps for timeout.

Each regime runs the same inputs for ETF, BTC and ETH at 1x, 2x and 3x,
giving 36 comparisons. BTC and ETH are alternatives within one $225
crypto sleeve. The other $225 represents the ETF sleeve. The $50 reserve,
owner BTC and $425 breaker remain untouched. No capital moves.

## One-way costs relative to the midpoint

The fixed fee assumptions follow [FLEET-657](FLEET-657.md). Multiply
maker and taker fees by the stress tier, leaving spread, chase and adverse
selection unchanged. ETF costs 5 bps on either side at 1x. Crypto costs
15 bps passive and 25 bps aggressive at 1x. Two crypto taker sides incur
50, 100 or 150 bps of fees before spread.

Let h be half the full spread. A passive fill captures h and bears the
conditional average adverse loss A. Set A to zero for benign fills or
include the expected incidence of adverse moves in A. A miss crosses at
the opposite touch plus incremental drift. The fixture specifies a chase
cost C after a full rest and D after the shorter timeout. Let p be the
modeled probability of a complete passive fill and q the expected share
of quantity filled passively by timeout. Both weight the same passive leg.

| Quantity | Cost in bps |
|---|---|
| Immediate `taker_collar` T | h + taker fee |
| Passive fill F | maker fee − h + A |
| `maker_rest` | p F + (1 − p)(T + C) |
| `maker_timeout_cross` | q F + (1 − q)(T + D) |

Multiply each expected cost by 225 / 10000 for USD. A negative value
represents a modeled spread benefit. If F < T, resting is strictly cheaper
when p > C / (C + T − F). Equality is a tie. If F ≥ T, even a certain
fill cannot beat crossing. The threshold is then JSON `null` or Markdown
`impossible`, including the all-tie case. Zero chase with F < T gives a
zero threshold, so any positive p improves on T.

The model uses exact `money.Decimal` arithmetic for costs, comparisons and
thresholds. Only the CLI builds `WireDecimal` strings. Cost scales of 13
bps decimal places and 17 USD decimal places preserve even six-place
weights applied to half spreads. The exact threshold is the quotient of
the two six-place bps terms. The 18-place probability is rounded for
display. Neither the comparison nor USD conversion uses rounded inputs.

## Example result

The flat BTC 1x comparison has a 14 bps passive leg and a 33 bps missed
rest. The report includes this row.

```json
{"asset":"BTC","fee_multiplier":1,"maker_fee_bps":"15","taker_fee_bps":"25","taker_collar":{"expected_cost_bps":"27.0000000000000","expected_cost_usd":"0.60750000000000000"},"maker_rest":{"expected_cost_bps":"18.7500000000000","expected_cost_usd":"0.42187500000000000"},"maker_timeout_cross":{"expected_cost_bps":"25.2500000000000","expected_cost_usd":"0.56812500000000000"},"breakeven":{"numerator_bps":"6.000000","denominator_bps":"19.000000","probability":"0.315789473684210526"},"maker_rest_beats_taker":true}
```

Trending BTC at 1x ties at p = 0.5. In the gap example, the BTC threshold
is impossible at 1x and finite at 2x. The high-volatility spike has no
winning rest probability at any tier. All 14 impossible comparisons are
retained in both formats.

## Changed files and evidence

- `internal/execsim/maker_fill.go` and `internal/execsim/maker_fill_test.go`
  define and check the fee grid, exact weighting, USD amounts, ties, zero
  chase, certain fills, negative costs and bounded input domain.
- `cmd/gelt-execsim/main.go`, `cmd/gelt-execsim/maker_fill_cmd.go` and
  `cmd/gelt-execsim/maker_fill_cmd_test.go` wire the command and check
  repeatable JSON and Markdown, decimal decoding, unsafe paths, malformed
  or incomplete fixtures and output errors.
- `docs/specs/FLEET-854.md` records the fixture, formulas and sample row.

All ten focused tests passed under the race detector after the correction.
The initial Linux run of
`go test -race -p 2 -count=1 ./internal/execsim ./cmd/gelt-execsim ./test/archcheck`
passed with Go 1.26.12. The PR records final source identities, repository
gates and independent review.

The independent review of `5c0123d` identified a rejected partial-fill
case. `TestMakerFillPartialWithoutCompleteFill` reproduced the error
with the reviewed model. The correction validates p and q separately
within [0, 1] and checks both expected costs and the $0.48375 timeout cost.
