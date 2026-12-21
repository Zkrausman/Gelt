---
type: Specification
title: Causal market regime and lagged macro stress filter
ticket: FLEET-549
status: offline
activation: false
---

## Scope and changed files

- `pkg/regime/causal.go` and `pkg/regime/causal_test.go` add the classifier and exact sizing decision.
- `pkg/macro/lagged.go` and `pkg/macro/lagged_test.go` add offline release selection and stress detection.
- `docs/specs/FLEET-549.md` records the contract and focused evidence.

Legacy APIs remain unchanged. This is an offline library with no runner, broker, or service wiring.

## Decision contract

Call `macro.LoadLagged` with a reader, format (`csv` or `json`), required series ID, maximum age and inclusive stress threshold. CSV uses the header `series_id,obs_date,known_at_utc,value`. JSON uses an array with the same keys. Release timestamps accept RFC3339 or minute precision with a zone. `AsOf` filters both dates before selecting the newest observation and then the newest eligible revision. Duplicate releases for one date are rejected. Age runs from UTC midnight on the observation date. Missing or over-age data yields `UNKNOWN_MACRO`.

Pass the series and full chronological history to `CausalConfig.EvaluateCausal`. Only bars starting at or before the decision minus BarDuration count. Completed bars must have positive finite closes and nonoverlapping intervals. RequiredBars is at least three for the sample standard deviation of log returns, annualized by the square root of BarsPerYear. Above HighVolThreshold (a ratio), high_vol overrides trend immediately.

Trend starts at chop after warmup. Each rolling window measures first-to-last percentage change in basis points. Entry requires reaching EnterTrendBPS in either direction. A trend persists while its directional change exceeds ExitTrendBPS. Each transition requires MinPersistBars consecutive matching candidates.

Sizing precedence is warmup (zero), missing/stale or stressed macro (configured Conservative in [0, 0.5]), high volatility (0.5), then normal (1). ReasonCode identifies the controlling branch. Indicators use floating point. Multiplier validation and output use exact money.Decimal throughout.

## Focused evidence

Go 1.26.12 with GOFLAGS=-buildvcs=false, GOTMPDIR=$HOME/.cache/gotmp and GOMAXPROCS=2 ran
`go test -p 2 ./pkg/regime/... ./pkg/macro/...` successfully.
Synthetic tests cover warmup, incomplete and future bars, ±5 bp noise, three-bar persistence, volatility, delayed publication of the December 10 observation until December 12 at 15:00 UTC, revision ordering, expiry, and exact sizing limits. These checks establish offline behavior only.
