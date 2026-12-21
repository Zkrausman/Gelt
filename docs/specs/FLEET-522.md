---
ticket: FLEET-522
scope: offline BTC/USD daily compiler and replay
activation: false
---

# Daily moving averages

Use pkg/strategies/daily.go CompileDaily, then NewState and Observe or
pkg/backtest/daily.go ReplayDaily. The complete level packet is

```json
{"schema":"crypto-rules/v2","venue":"alpaca","symbol":"BTC/USD","timeframe":"1d",
 "feature":"ma_pair","kind":"sma","fast":20,"slow":100,"warmup":101,
 "entry":"above","exit":"at_or_below","position":"LONG","target_weight":1}
```

Choose sma or ema for both windows, 1 <= fast < slow <= 8760.
EMA seeds each window with its first arithmetic mean then uses 2/(n+1).
Indicators use float64. Warmup counts eligible closes and must be at
least slow + 1. The alternative pair crosses_above / crosses_below
requires previous <= and current >, or previous >= and current <.
Equality holds the prior target on events and means CASH on levels.
Replay the original prefix to restart, including the EMA seed. A fold
starts with cash and follows the target including pre-fold signal history.

Observe takes consecutive midnight UTC ends and a recorded availability
time no earlier than the end and no later than the UTC midnight decision.
Replay takes opening dates and models availability one minute after end.
At D open only D-2 and earlier closes enter the signal. Use first=152
for #337, with 25 bp fees, 5 or 10 bp slippage, exact rational balances
and final close liquidation. SHA-256 covers the JSON daily decisions and
post-fill balances. This profile has no intake, evidence or qualification
authority. A future intake adapter would need separate v2 evidence
validation and dispatch before the pinned hourly pkg/rules.Registry.Compile
gate. No claim about end-to-end paper coverage.

## Evidence

pkg/strategies/daily_test.go covers EMA6/95 and SMA7/21 events, restart,
timing and invalid packets. pkg/backtest/daily_test.go runs
pkg/backtest/testdata/daily_oracle.py against unchanged benchmark519
targets and trades on synthetic data. The private pinned BTC cache also
matched all 3,630 daily decisions and opening and final balances across
2022–2026 at both costs, with identical repeat digests. Reproduce with

```sh
GELT_519_CACHE="$D/cache" go test ./pkg/backtest -run TestDailyBenchmark519 -count=1 -v
go test ./pkg/strategies ./pkg/backtest ./pkg/rules
```

Existing TestResearchIntake exercises both hourly packets. No v1 changes.

The independent review reproduced a false LONG when SMA20 and SMA100
both equaled 40000.16. TestDailyExactSMATie now requires CASH. Within
float64 roundoff the SMA predicate compares exact decimal cross-products.
Observe uses shortest round-trip decimals. Replay uses ObservePrice to
retain supplied precision, including distinct prices rounding to one float
(TestDailyDecimalOrder).
