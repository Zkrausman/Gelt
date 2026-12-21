---
ticket: FLEET-559
title: Exact drift-band portfolio plans
scope: offline library
activation: false
---

# Exact drift-band portfolio plans

## Scope and files

- `pkg/portfolio/drift_planner.go` adds the pure `PlanDrift` API and its wire representations.
- `pkg/portfolio/drift_planner_test.go` exercises the public API with synthetic portfolios.
- `docs/specs/FLEET-559.md` defines the model and verification scope.

Legacy portfolio types and methods are unchanged. There is no broker, account, database or order-submission path.

## Model

Supply all long holdings, including zero-target exits, plus available USD cash. A new allocation has zero quantity and a positive mark. Equity is initial cash plus marked holdings. Every weight, rate and band is a fraction. Each asset has a positive USD price and a nonnegative caller-estimated gross benefit per dollar rebalanced over the caller's horizon. Unspecified benefit is zero. The planner charges the fee and slippage rates in cash on each planned notional. The hurdle compares the benefit rate with twice their sum, equivalent to comparing dollar benefit with round-trip costs at the same notional. Equality passes.

Bare non-BTC tickers represent securities. Except for supported BTC and XBT aliases, bare symbols ending in USD (such as `ETHUSD`) are rejected as ambiguous. Use `BASE/USD` for crypto with a minimum of $10 or the configured minimum, whichever is greater. Symbols are trimmed and uppercased. BTC and XBT, bare or paired with USD using no separator, slash, dash or underscore, normalize to `BTC/USD` before duplicate checks. Other BTC or XBT prefixes fail closed. Every BTC sale is restricted to inventory above the owner’s 0.000207247 BTC floor, including under the zero-value policy. The planner applies minimum notional and computes cash costs on the clipped amount. The guard cannot restore inventory already below that floor.

Target weights must sum to at most one minus the cash reserve fraction. The plan pins the reserve to starting equity. A drift at or inside the band is suppressed. Sales precede purchases, both in canonical symbol order. Only net proceeds from eligible sales fund purchases. Each purchase is capped at the excess cash divided by one plus the one-way cost rate. The minimum and benefit hurdle apply after sizing. The planner rejects a portfolio if the simulated final cash still falls short of the reserve.

A binding floor can produce a partial trade or skip. The reason on a skipped amount below the minimum is `below_minimum` for a positive clipped amount, or the binding floor for zero capacity. A zero-drift skip has an empty side. Repeating the same snapshot produces the same plan without mutating inputs. Exact arithmetic preserves starting equity as final cash plus final marked holdings plus expected fees and slippage. JSON uses `money.WireDecimal` strings at 18 places for display. Retain in-memory `money.Decimal` values for exact calculations, including recurring quantities. The planner models neither execution precision nor actual broker fees.

## Verification

```bash
GOTOOLCHAIN=go1.26.12 GOFLAGS=-buildvcs=false GOTMPDIR=$HOME/.cache/gotmp GOMAXPROCS=2 go test -p 2 ./pkg/portfolio/...
```

Passed locally with synthetic tests covering inclusive bands, minimum sizes, round-trip hurdle boundaries, target and funded reserves, protected BTC and aliases, invalid inputs, input permutation, exact conservation and rendering a recurring 50/3 quantity. No market or account access was exercised.
