---
ticket: FLEET-526
scope: offline single-symbol daily spot research
activation: false
---

# Daily breakouts and volatility sizing

The new entry points are CompileDailyV3 in pkg/strategies/daily_v3.go
and ReplayDailyV3 in pkg/backtest/daily_v3.go. Their daily_v3_test.go
siblings and pkg/backtest/daily_v3_pinned_test.go cover compilation, observation, execution and replay. No v1
registry or v2 entry point changes. No data acquisition or order routing.

## Closed JSON packets

```json
{"schema":"crypto-rules/v3","venue":"alpaca","symbol":"ETH/USD","timeframe":"1d","position":"LONG","target_weight":1,"feature":"donchian_channel","kind":"close","entry_n":150,"warmup":151,"sizing":"fixed"}
```

BRK150 is long only on a close strictly above all 150 preceding closes.
Equality or any other miss returns to cash immediately. For classic
Donchian use kind high_low, entry_n 20 and exit_m 10. Enter strictly
above the prior 20 highs and stay long until strictly below the prior
10 lows. Equality retains the previous position. Both windows exclude
the observation being evaluated. Reset the latch to cash at each fold.

```json
{"schema":"crypto-rules/v3","venue":"alpaca","symbol":"BTC/USD","timeframe":"1d","position":"LONG","target_weight":1,"feature":"ma_pair","kind":"sma","entry_n":20,"exit_m":100,"warmup":101,"sizing":"realized_vol_sizing","window":20,"target_vol":0.4}
```

For SMA the two periods denote fast and slow. Long requires fast above
slow. Either sizing mode works with any signal. Only BTC/USD and ETH/USD
are supported. Windows are 1 through 8760, at least two for sample
volatility. Warmup counts eligible closes and must exceed every window.
Before readiness the weight is zero and a premature fold fails.

Use annualized sample deviation of the latest window of simple daily
returns through the eligible close, scaled by sqrt(365). A long signal
gets min(1, target_vol / volatility). Zero volatility means zero weight
even when the signal remains long. This intentionally differs from
#337's full exposure at zero volatility. Nonfinite volatility or ratios
also yield zero before capping. No voltrend equivalence claim.

At UTC open D only through D−2 is available. Model each completed bar
as known one minute after its exclusive end. Start with $10,000 cash.
Floor the float64 weight's shortest round-trip decimal to basis points.
Use exact rational NAV and trade arithmetic, 5 or 10 bp adverse prices,
25 bp fee, $10 minimum and floor receipts to nine asset or six USD
places. Mark residual units explicitly after final close liquidation.

## Evidence

Run from the root with GELT_519_CACHE pointing to the private #337 cache
directory. Only the original SHA-256 verified page is accepted. The tagged
test requires this variable and fails if missing. Keep bars and dated signals private.

```sh
export GOFLAGS=-p=2 GOMAXPROCS=2 GOTOOLCHAIN=go1.26.12
flock /tmp/zack-gelt-heavy-tests.lock go test -tags=gelt_pinned_daily ./pkg/strategies ./pkg/rules ./pkg/backtest -count=1
```

Local TestDailyV3Pinned519 executed benchmark519.targets for both assets,
2022 through 2026-12-20, using 152 prefix days per calendar fold.
All 3,630 BRK150 signal bytes and 3,630 classic Donchian bytes matched.
Each replay digest repeated at 5 bp. Synthetic cases exercised a 10 bp
partial allocation, exact receipts, equality, warmup, invalid inputs,
late availability, zero variance and overflow. The comparison concerns
signals only. It grants no qualification, trading or spending authority.
