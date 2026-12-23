---
ticket: FLEET-647
base: 93b363695e101e05fbc1d284ba3c738e0c7666e1
scope: offline exact alpha primitives and invented parity vectors
tier3_locked: true
activation: false
---

# Exact next-open allocations for crypto-rules/v5.2

`pkg/rules/v5_2.go` exposes CompileV52, NewState and Observe.
`research/intake/v5_2.py` provides compile_v52, emit and evaluate.
These independent evaluators reuse the respective v5.1 arithmetic helpers.
There is no registration, qualification, broker, order or service integration.
The owner reserve of 0.000207247 BTC is unchanged. Paid spend is zero.

## Packet and frame

The complete packets in `testdata/wire_contracts.json` under `v5_2` define
the wire format. Require unique keys, explicit inactive zeros, UTF-8 JSON
up to 16384 bytes, venue alpaca, LONG, zero cash carry, rv20 sizing,
atr_trail stop and a timeframe of 1h or 1d. Integers only. Window is
2–365 bars, ATR period 2–72, ATR multiplier 1–100000 bps and per-bar
volatility target 1–10000 bps. Symbols are distinct USD pairs drawn from
AVAX, BTC, ETH, LINK, LTC and SOL. Sort non-pair symbols. Preserve the
ordered pair. Emit compact JSON with sorted keys and no trailing newline.
Allocation rows always sort by symbol.

Every UTC frame must contain exactly one completed, positive, consistent
OHLC candle per symbol. Open times align to the interval and availability
must equal the close. Reject gaps, duplicates and incomplete frames before
advancing Go state. Python accepts Unix seconds and plain decimal strings
using the v5.1 frame contract. Targets apply at the following open.
Stay in cash until max(21, window + 1, atr_period) complete bars are
available. Retain at most max(21, window + 1) closes, window + 1 highs
and lows, and atr_period true ranges per asset.

## Feature definitions

- **regime_trend_filter** requires all six symbols, top_k from 1 to 6,
  vol_cap_bps from 1 to 10000 and band_mult_bps zero. Require a positive
  mean BTC and ETH window return. The population volatility of the last
  20 equally weighted BTC and ETH single-bar simple returns must be at
  most the cap. Rank unstopped assets strictly outperforming the benchmark
  window return by descending return, then ascending symbol. Take at most
  top_k and reserve that many slots even if fewer qualify.
- **donchian_breakout_vol** uses one to six symbols, one slot each. Set
  top_k, vol_cap_bps and band_mult_bps to zero. Enter on a close strictly
  above the preceding window's highest high. Stay until a close strictly
  below the preceding lowest low, an ATR stop or zero sizing.
- **pairs_spread_reversion** requires two ordered symbols, top_k and
  vol_cap_bps zero, band_mult_bps from 1 to 100000 and one shared slot.
  Form the first close divided by the second. Divide by the prior window
  mean ratio and subtract one. Enter only if the absolute spread strictly
  exceeds the band multiple of the prior normalized population standard
  deviation. Buy the first leg on a negative spread and the second on a
  positive one. Hold until the spread reaches or crosses zero, the stop
  fires or sizing reaches zero. A crossing may select the opposite leg
  only if it independently clears the entry band. A stop flattens the pair
  for that decision. Neither channel nor ratio thresholds include the
  observation being tested.

Use exact rationals and compare squared thresholds. For each selected leg,
floor target_vol_bps divided by the population standard deviation of the
last 20 simple returns, cap at 10000 and divide by slots rounding down.
Zero volatility gets zero weight. Leave every remainder in cash. Seed a
new holding's peak at its decision close. On subsequent frames ratchet the
stop upward to peak high minus the ATR multiple. ATR is the arithmetic
mean of true ranges including the current bar, with high minus low on
the first observation. A close at or below the stop forces zero weight.

## Evidence and file boundaries

`pkg/rules/v5_2_test.go` and `research/intake/test_v5_2_parity.py`
generate 12 deterministic 64-frame traces without raw market inputs.
Compare canonical packet and full allocation bytes, plus each frozen
SHA-256 and frame 30 allocation. Tests cover rejected packets and frames,
prefix causality, warmup, stops, ranking ties, cap and trend gates, ordering,
cash remainder and state isolation. These are mechanics tests only.

The original eight corpus keys and values compare equal after parsing.
Only the v5_2 array was appended. The sole change to
`test/shadow_e2e/wire_replay_test.go` is the approved whole-file digest
literal on line 71, from
`cdb1ac14ccf88fde6c8b91f316174fb894213ff64bbc7e9c55eac4e1d3a945bf`
to `00d2a15e2b062e70dd0f180eed6ddbd78b9f23a391cefa79315876192842b8f6`.
All prior assertions and time limits remain in force.

Run the following under the shared heavy-test lock. See the PR for
exact-source results and local timing limitations.

```sh
go test -p 2 -race ./pkg/rules/... ./test/shadow_e2e/...
python3 -m unittest research/intake/test_v5_2_parity.py research/intake/test_wire_contracts.py
```
