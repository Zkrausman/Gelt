---
ticket: FLEET-499
scope: offline BTC/USD holdout qualification
profile: crypto-rules/v1
---

# Qualifying one fixed selection

Run from a directory containing the packet and plan. Use the FLEET-498
compiler's accepted native config digest. Commit the plan SHA-256 before
holdout exposure and supply an independent dataset SHA-256 when available.
Both pins cover exact file bytes. The caller attests freeze history, source,
rights and authenticity. Hash matching alone cannot establish those facts.

```
go run ./cmd/gelt-qualify packet.json plan.json PLAN_SHA256 TAPE_SHA256 < tape.json
```

Example plan for pkg/rules/testdata/btc-native.json

```json
{
  "ConfigSHA256":"fe21189fff5651c26bcf3e87c3a6b173f53bfdfe3309cbead0f1f2b7fb5f2147",
  "Source":"local-feed", "Alias":"BTCUSD", "Controls":"CASH+PASSIVE",
  "FrozenAt":"2026-01-01T00:00:00Z",
  "Folds":[{"Start":"2026-01-02T01:00:00Z","End":"2026-01-03T01:00:00Z"}],
  "InitialCash":"100",
  "Costs":{"FixedFee":"0","FeeBps":"25","BuyAdverseBps":"5","SellAdverseBps":"5"},
  "MinSamples":24,"MinNetReturnBps":0,"MaxDrawdownBps":200
}
```

Use Metadata for optional plan notes. No optimization fields. Supply a JSON
object with Source matching the plan, Pair BTC/USD, Origin native and Rows
of consecutive hourly bars (up to 10000 bars and 16 MiB). Example row

```json
{"Start":"2026-01-01T00:00:00Z","End":"2026-01-01T01:00:00Z","known_at":"2026-01-01T01:00:00Z","Open":100,"High":101,"Low":99,"Close":100,"Volume":1}
```

Only BTCUSD maps to this native pair. Synthetic=true on the dataset or a
required row invalidates proof. Extra tape annotations are ignored. Each
fold starts flat with N+1 unscored closes for an N-bar return. Decisions
use only closes known by that UTC close. Exit wins ties. The following
bar's open can share the same UTC boundary. Indices are fold-local including
warm-up except explicitly labeled source and scored indices. Final signals
cannot fill outside the half-open window. Positions mark to the last close.

MinSamples counts scored hourly bars across disjoint chronological folds.
Each fold must meet both limits, comparing exact net equity gain over initial
cash and peak-to-close drawdown in basis points. Accounting units are 1e-8
USD. The $10 model entry budget includes buy fees. Gross principal excludes
fees and may fall below a venue minimum. CASH stays flat and passive buys
once at the first scored open under identical costs. No provider calls,
observed fills, promotion or trading authority.

## Files and evidence

- cmd/gelt-qualify/main.go and pkg/backtest/qualification.go validate pins,
  schedule and inputs, then emit PASS, FAIL or NOT_PROVED.
- pkg/backtest/causal.go, causal_comparison.go and causal_window_comparison.go
  share prefix execution, control timing and scoring with legacy profiles.
- pkg/rules/compiler.go and pkg/strategies/dynamic_strategy.go expose shared
  JSON admission and scalar comparisons.
- pkg/backtest/qualification_test.go covers reproducibility, suffix isolation,
  cost and drawdown breaches, missing evidence, freeze and overlap checks.
  Focused tests passed. Two CLI runs on invented contract fixtures yielded
  byte-identical receipts with two scored bars. This tests mechanics only.
