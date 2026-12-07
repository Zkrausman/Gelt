# Gelt Equity Risk Governance Engine (`pkg/risk`)

The `pkg/risk` package provides position sizing validation, adaptive asset guardrails, daily loss caps, and pre-close window detection for Gelt.

## Read-only portfolio risk report

`AnalyzePortfolioRisk(PortfolioRiskInput)` is a separate, pure aggregation API
for an explicitly supplied option-position snapshot. It does not call the
governance methods above or read account, market, configuration, provider,
strategy, or execution state. The result identifies its basis as
`caller_supplied_unverified`.

Each position requires a unique nonempty ID, underlying label, `call` or `put`
type, nonzero signed quantity, and positive contract multiplier. Positive
quantity means long and negative means short. Option marks and underlying spots
are nonnegative USD per share; delta, gamma, theta, and vega are caller-supplied
per-share values. Greeks are multiplied by signed quantity and contract
multiplier. Delta adjusted USD exposure also multiplies delta by supplied
underlying spot. Theta and vega retain the units/conventions of the supplied
Greeks. The package does not price options or normalize vendor conventions.

Gross option market value sums absolute marked position values; net market
value preserves signed quantity. Gross delta adjusted exposure sums absolute
position exposures; net exposure preserves sign; absolute net is the absolute
value of the net sum. Drawdown is calculated from supplied peak and current
equity as `(peak-current)/peak*100`; it is not observed account drawdown.
Optional maximum exposure and drawdown values produce informational status
labels only and have no allow, block, alert, or action effect.

Nil or omitted marks, spots, Greeks, or equity values remain unavailable.
Each aggregate has independent required/available counts and sorted missing
item IDs; an aggregate value is nil if a required input is missing. An empty
explicit `positions: []` is a complete zero-position snapshot. An omitted or
null positions list is invalid. Limits are nil (unconfigured) or nonnegative;
zero is a real configured threshold. Exposure limits are at most `1e24` USD
and the drawdown limit is at most `10000` percent.

The API accepts at most 1000 positions. IDs are at most 128 UTF-8 bytes and
underlying labels at most 64; neither may be empty, have surrounding
whitespace, or contain control characters. Quantity is a nonzero integer in
`[-10000, 10000]`; multiplier is an integer in `[1, 10000]`. Option mark is
`[0, 1e6]` USD/share, spot is `[0.01, 1e6]` USD/share, and each supplied Greek
is finite in `[-1e6, 1e6]` in its caller-defined unit. Current and peak equity
must be finite with absolute value at most `1e15`; a supplied peak must be
positive, and current equity may not exceed a supplied peak. Aggregation uses
float64 and is for reporting, not exact accounting or trading decisions.

## Offline option scenario stress report (M23)

`AnalyzeOptionStress(OptionStressInput)` evaluates explicitly supplied
European call/put positions over the Cartesian product of reference-spot
multipliers, additive decimal-IV shifts, and elapsed 24-hour decay days. The
reference uses the supplied spot, each supplied annualized IV, and zero decay.
Each cell reports complete signed net model value and net Greeks only when all
positions support the metric. Scenario value change is relative to the
reference and is nil if either aggregate is unavailable. At exact expiration
intrinsic value remains available and Greeks are nil; a horizon beyond any
position's expiration is reported unavailable without assuming settlement.

IV skew is described per expiration and option type using the unweighted
least-squares slope of IV against `log(strike / reference spot)`; fewer than
two distinct strikes produce a nil slope. If distinct strikes collapse to the
same finite-precision regression coordinate, the slope is nil with status
`insufficient_moneyness_resolution`. Term structure reports the unweighted
median, minimum and maximum supplied IV by expiration and a descriptive slope
per year when at least two expirations are supplied; indistinguishable
finite-precision times leave it nil with `insufficient_time_resolution`.
Repeated positions at the same expiration/type/strike count as one surface
observation and must agree on IV. These are summaries of caller values, not
fitted surfaces, forecasts or recommendations.

The request requires one underlying, an as-of instant, spot, continuous annual
rate/yield, 1-200 positions and nonempty shock axes (at most 9 values each and
729 scenarios total). Expirations lie between as-of and 3650 24-hour days
later. Spot multipliers are `[0.1, 10]`, additive IV shifts are `[-1, 1]`,
decay is `[0, 3650]` days, and position/scenario cells are capped at 25,000.
Position quantity and multiplier are each bounded by 10,000; strike is
`[0.01, 1e6]`; supplied IV is `[0.01, 5]`. Spot and pricing assumptions use
`pkg/pricing` bounds. With positive time remaining, a shocked spot, time, or IV
outside that model domain is unavailable with a fixed reason and coverage,
never clamped. At exact expiration, an IV shock does not affect intrinsic value
and Greeks remain unavailable. All amounts use caller quote units and bounded
float64 analysis. No provider, strategy,
alert, account, circuit-breaker or execution path is invoked.

## Architecture

```mermaid
graph TD
    CLI["cmd/gelt/main.go"] --> Risk["pkg/risk/risk.go (RiskLimits)"]
    Order["Order Request ($USD Notional)"] --> Validate["ValidateTrade"]
    Risk --> Validate
    Adaptive["GetAdaptiveRiskGuardrails (SPY/QQQ/TSLA)"] --> Profile["AssetRiskProfile"]
    Validate --> Pass["Approved Order"]
    Validate --> Fail["Risk Violation Rejection"]
```

## Features

- **Adaptive Guardrails**: Tailors intraday stop-loss and profit target percentages based on asset class volatility (e.g. SPY: 0.35% / 0.70%, TSLA/NVDA: 1.50% / 3.00%).
- **Account Scaling**: Calibrates trade size and daily loss limits between production accounts and $50 paper test accounts.
- **Pre-Close Execution Window**: Detects 3:50 PM - 3:59 PM ET intraday exit windows.
