---
ticket: FLEET-617
base: de2411affa520a4be0898971046b5e62c4d48502
scope: offline synthetic tests
activation: false
---

# Money, options and sandbox boundaries

- `internal/money/edge_test.go` compares exact numeric JSON and fixed-scale
  quoted JSON for zero, negatives and signed dust down to 1e-18. Neither
  output uses exponents. Malformed JSON and nonfinite values fail. Direct
  division by zero in `Decimal.Quo` panics through `big.Rat`, while a JSON
  fraction with a zero denominator returns a decode error.
- `pkg/options/edge_test.go` exercises contract admission and calls the
  existing payoff and Greeks implementations in `pkg/pricing`. Admission
  permits zero IV at the other limits. Pricing requires positive volatility
  and spot. At maturity only intrinsic value is available. Deep in- and
  out-of-the-money calls and puts have limiting sensitivities at a short
  positive tenor. Expiration payoff accepts zero terminal spot.
- `pkg/robinhood/edge_test.go` uses an in-memory SQLite journal and a
  serial in-process quote transport with a fixture-only URI. It checks
  missing sandbox dependencies, a fractional fill, a precise quote,
  truncated JSON, an RPC error, missing prices, malformed content and an
  invalid price alongside a valid ask. No credentials or listener are used.

## Observed discrepancies

1. `NewWireDecimal` describes ties to even. The actual fixed-scale result
   for 0.005 and -0.005 at scale two is 0.01 and -0.01. The tests record
   the observed half-away-from-zero behavior.
2. `ExecuteSandboxOrder` requires a config and journal but accepts zero
   quantity. With a synthetic $10 amount it returns FILLED at price zero.
   This is a simulator validation gap. The test records the current result
   without granting execution authority.

Only the three new tests and this note changed. Production behavior and
existing tests remain unchanged.

## Linux verification

`go test -p 2 -race -count=1 ./internal/money/... ./pkg/options/... ./pkg/robinhood/...`
passed all five packages under Go 1.26.12. The focused race run with
`-v -run '^TestEdge'` passed eight top-level tests and 16 named subtests.

| Package | Tests | Named subtests | Focused time |
| --- | ---: | ---: | ---: |
| internal/money | 3 | 6 | 1.015s |
| pkg/options | 3 | 5 | 1.011s |
| pkg/robinhood | 2 | 5 | 1.030s |

`go test -p 2 -count=1 -v ./test/archcheck/...` passed. M1, W and 17
were zero with 35/47 packages reached, 12 existing islands and none added.
