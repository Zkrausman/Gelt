---
ticket: FLEET-600
scope: offline risk arithmetic
base: f0f15fb68d0857d862a0c04fdf3033a93b3facc6
activation: false
---

# Exact trade and options limits

`pkg/risk/risk.go` retains the public float signatures. After finite checks,
`money.Ratio` interprets each input as its shortest round-trip decimal.
Precision lost before the call cannot be recovered. Trade amounts and caps
use fractional cents. Both equity and portfolio checks allow equality and
skip the position percentage only for a zero portfolio.

Options exposure uses the integer contract count and a 100-share multiplier.
Exposure and the loss cap must pass decimal range checks. Implied volatility
and projected loss reject only strict excesses after validation. Only the
successful exposure is converted back to float for the caller.

The constructors keep the original override policy. NaN, negative values
and zero use defaults. Positive infinity still propagates in uncapped
configuration fields, including the stop setting. An infinite full-account
position cap therefore still fails trade validation. The test-account
position cap stays at or below 20%.

`pkg/risk/risk_test.go` exercises the public entry points, adjacent values,
zero and invalid inputs, subnormal amounts, large integer quantities and
overflow. On the base, a $0.07 position in $1 failed a 7% cap, while the
next float above $0.21 passed a 7% loss cap on $3. Both regressions now pass.
This spec is the only other changed file.

## Verification

`go test -p 2 -v -count=1 ./test/archcheck/...` passed before and after.
M2 fell from **35 to 9**. Comparing individual findings shows 26 removals
in `pkg/risk/risk.go` and no additions.

| Function | Removed |
| --- | ---: |
| EquityRiskProfile.ValidateEquityTrade | 7 |
| OptionsRiskProfile.ValidateOptionsTrade | 8 |
| DefaultRiskLimits | 2 |
| TestAccountRiskLimits | 3 |
| RiskLimits.ValidateTrade | 6 |

M1, W and 17 stayed at zero. Reachability stayed at 35/47 with 12 existing
islands and zero new ones. The nine remaining M2 findings are unchanged
in config, robinhood and shadow.

`go test -p 2 -count=1 ./pkg/risk/... ./pkg/strategies/... ./pkg/backtest/... ./pkg/server/...`
passed under Go 1.26.12 with no caller or checker changes.
