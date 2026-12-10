---
type: specification
title: Configurable Slippage and Spread Simulation Model
updated: "2026-12-10"
---

# Configurable Slippage & Spread Simulation Model

## Overview
To close the gap between shadow trading PnL and live trading PnL, Gelt implements a configurable slippage model into the shadow ensemble engine. This simulates real-world bid/ask spread and execution latency that varies by asset class.

## Asset Classes & Defaults
The `SlippageConfig` within `AppConfig` controls the slippage applied. The defaults are:

| Asset Class | Typical Spread | Config Field |
| --- | --- | --- |
| Crypto | 0.15% | `crypto_pct` (0.0015) |
| Equity | 0.03% | `equity_pct` (0.0003) |
| Options | 2.50% | `options_pct` (0.025) |

## Execution Mechanics
Slippage acts as a drag on both entries and exits, ensuring shadow trades accurately model live profitability.

- **On BUY / Entry**:
  - `FillPrice = MarketPrice * (1 + slippagePct)`
- **On SELL / Exit** (including Targets, Stop Losses, and EoD Sweeps):
  - `FillPrice = MarketPrice * (1 - slippagePct)`

The slippage effectively raises the break-even threshold. The specific `SlippageUSD` dollar drag is recorded continuously and incrementally within the `ShadowTrade` struct.

## Deterministic Regression Invariants

For a long options position, a simulated BUY entry is a debit and its adverse fill must be above the market price. A simulated SELL exit receives credit and its adverse fill must be below the market price. In either direction, recorded `SlippageUSD` is the absolute fill-to-market difference multiplied by quantity, while P&L uses the adjusted fill.

`TestShadowSlippageDebitAndCreditAdverseSigns` exercises both paths through separate shadow sessions using fixed time, deterministic strategy output, and in-memory market-data overrides. It verifies the persisted market price, fill, slippage rate, and dollar slippage without invoking a broker or network provider.

## Change, Review, and Verification Record

- Changed files: `pkg/shadow/ensemble_test.go` and `docs/specs/slippage_model.md`. Production behavior is unchanged.
- Candidate head `b41c9f7774fa6aa0e4781f59cfdc45eedc9cf8e1` received independent functional and adversarial reviews with no blocker or high-severity findings. The functional review caught and prompted correction of the session-count wording above; final review of this closeout entry is pending.
- On that candidate head, `go test -p 1 ./pkg/shadow -run '^(TestShadowSlippageDebitAndCreditAdverseSigns|TestEnsembleEngineSlippage|TestEnsembleEngine_StopLossExit|TestEnsembleEngine_SellSignalExit)$' -count=1` and `git diff --check` passed. Both checks will be rerun after this closeout update.
- Full local race, vet, and build gates are deferred under the owner's resource instruction; hosted CI is pending.

## Auditability
`ShadowTrade` separates the theoretical price from the actual fill price:
- **`MarketPrice`**: The raw last price from the Robinhood MCP at signal generation.
- **`FillPrice`**: The slippage-adjusted execution price (used for PnL).
- **`SlippagePct`**: The slippage rate applied.
- **`SlippageUSD`**: Dollar cost drag (`|FillPrice - MarketPrice| * Quantity`).
- **`SignalTime`**: Timestamp when the signal was issued.
