---
ticket: FLEET-561
scope: offline six-asset daily rotation
schema: gelt.rotation.replay.v1
activation: false
---

# Rotation replay

## Files and use

- `research/rotation/__init__.py` defines the daily panel, rankers, controls,
  sleeve accounting and family statistics.
- `research/rotation/__main__.py` reads local JSON and writes one atomic report.
- `research/rotation/test_rotation.py` checks synthetic replays and the CLI.
- `docs/specs/FLEET-561.md` records the assumptions and evidence.

Run from the repository root with a local daily panel and separate output path.

```sh
python3 -m research.rotation --input panel.json --out report.json --k 2 --buffer 1 --cadence weekly
python3 -m unittest discover -s research/rotation
```

Map each of BTC/USD, ETH/USD, SOL/USD, AVAX/USD, LTC/USD and LINK/USD to
an array of lake rows, for example `{"t":"2020-01-01T00:00:00Z","o":99,"c":100}`.
Require the same contiguous UTC midnight calendar and positive numeric
prices across all six series. An absent or null open indicates a missing
execution price. Every close is mandatory. Stale bars are rejected. Other
OHLCV fields are unused. Supply at least 153 days. The common 152-day
prefix is warmup. The report binds the input by canonical SHA-256 and
shares a single scored calendar across all daily return vectors.

## Decisions

At each scheduled open, rank by 30-day simple momentum ending at the
previous close. Exclude zero and negative momentum against zero-yield
cash. The three fixed candidates use raw momentum, momentum divided by
sample daily volatility, and momentum divided by downside RMS across
the same 30 daily returns (nonnegative returns contribute zero to
downside). Both denominators have a one-basis-point floor. Break ties
by symbol. Assume the final prior close is available before execution.
The caller must establish that timing before applying any real panel.

K defaults to two and ranges from one through six. Keep eligible
incumbents ranked through K plus the buffer (default one, zero to six),
then fill freed slots in rank order. Each slot starts with 1/K of
$10,000 and compounds independently. Unfilled slots stay in cash.
Incumbents keep their units. The first scored open anchors weekly,
biweekly or monthly intervals of 7, 14 or 30 UTC days respectively.

A required missing open blocks the whole planned basket, leaves existing
positions untouched and records MISSING_OPEN with the target and missing
symbols. No substitute, stale price or same-day rerank is used. Rotation
waits for the next scheduled decision. FILTER_CASH records an empty
eligible set with no blocked execution. Daily returns mark actual holdings
at the close, including blocked and nonscheduled days.

## Controls, costs and inference

Equal weight buys six equal initial sleeves at the first complete scored
open and holds, allowing weights to drift. It retries daily until funded.
The AB control follows `research/portfolio/main.go` and the shadowfleet
`ab-50-50.json` manifest with isolated $5,000 sleeves. BTC holds when
SMA20 exceeds SMA100. ETH holds when the close strictly exceeds all
150 preceding closes. Both evaluate daily through D−2 per the existing
one-minute publication lag in `pkg/backtest/daily_v3.go`.

Charge 25 bp taker fees on both sides. Buy with cash after fees at
open × (1 + slip), sell at open × (1 − slip) and deduct fees from proceeds.
The three separate sensitivity runs use 5, 10 and 15 bp. Each executed
symbol-side is one trade. Holding is free. Fill tuples record symbol,
side and reference open. The same fractional, continuous sizing and
final close mark apply to every book. No forced liquidation, minimum
ticket or receipt rounding is simulated. These choices differ from
the Go portfolio harness. The first return includes deployment costs.

Per cost run, CSCV/PBO receives all three prespecified candidate columns,
one row per scored day. SPA and White Reality Check compare that same
matrix against each aligned control separately with actual trade counts.
Fewer than 15 fills in any candidate suppresses both family comparisons.
Research stats defaults apply, including 160 days minimum, eight CSCV
groups and 2,000 stationary draws. Preserve insufficiency and flat-series
results. No winner is selected. These diagnostics do not correct for
search across separate K, buffer, cadence or cost runs.

## Evidence and limits

Eight offline tests cover a missing winning open with an extreme rival
close, deferred exits, hysteresis, cadence, fee and slippage conservation,
cash and partial cash, exact SMA ties, control timing, deterministic CLI
output, malformed panels and the actual statistics calls on 168 aligned
scored days. Synthetic data establishes replay behavior only. No provider,
Go parity, actual fills, historical edge or promotion was verified.
