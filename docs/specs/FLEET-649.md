---
ticket: FLEET-649
base: ecd1d67083e996d6575ff1d726efe034851ea08e
scope: offline calibration of supplied fill records
tier3_locked: true
activation: false
---

# Fill calibration

`gelt-execsim calibrate` consumes JSONL on stdin and emits one
`gelt.execsim.calibration.v1` report on stdout. The following input is invented.

```json
{"symbol":"BTC/USD","side":"buy","decision_price":100,"fill_price":"100.1","fee_bps":25,"modeled_one_way_bps":25,"filled_at":"2026-01-01T00:00:00Z"}
```

Require these seven unique fields, a supported USD symbol, buy or sell,
positive prices, nonnegative fees and model, and an RFC3339 timestamp
with at most nine fractional digits. Times must be nondecreasing per
symbol. Equal instants retain input order. Reject empty streams, malformed
lines, scanner errors, lines reaching the 64 KiB scanner limit, streams
over 4 MiB and out-of-range report arithmetic. Invalid input exits nonzero
without a partial report. Diagnostics do not include input values.

## Reporting choices

The ticket specifies no window length or fill quantity. Use the most recent
20 fills per symbol, equally weighted, including shorter initial windows.
Only observed symbols appear. Use money.Decimal throughout. A buy costs
(fill minus decision) divided by decision times 10000, plus fee bps.
Reverse the price difference for sells. Favorable execution can be negative.
Preserve exact fractions in the money JSON encoding.

Each lifecycle observation reports the latest UTC fill time, window count,
mean realized and supplied modeled bps, and their signed difference.
List symbols in lexical order only when that difference strictly exceeds
10 bps. The example has 35 realized and 10 drift, so it does not breach.
The recommended floor is the greater of mean realized cost and 25 bps
for BTC/ETH or 40 for SOL/AVAX/LINK/LTC. These are descriptive estimates.
The existing 50 bps alt qualification floor and stress policy are unchanged.

## Files and evidence

- `internal/execsim/calibration.go` validates records and computes the report.
- `internal/execsim/calibration_test.go` covers tiers, signed improvement,
  exact boundary decisions, recurring quotients, eviction and input rejection.
- `cmd/gelt-execsim/main.go` dispatches calibrate before quotes and simulate.
- `cmd/gelt-execsim/main_test.go` checks deterministic stdout, diagnostics,
  no partial output and an unchanged temporary directory.

The focused race suites passed. The built binary flagged an invented
10.0000000000000001 bps drift and exited 1 on empty stdin. No market data,
private fills, credentials, accounts, sockets, service changes or paid
inference were used for calibration. The 0.000207247 BTC reserve is unchanged.
