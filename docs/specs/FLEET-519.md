---
ticket: FLEET-519
scope: private offline historical research
activation: false
---

# Daily benchmark protocol frozen before scoring

Use all completed Alpaca US 1Day bars requested from 2009 through
2026-12-20 inclusive. Coverage inspected before design. Reserve 2021 for
warm-up. Independent calendar years 2022–26 (last ends Dec 20), each
starting flat with $10,000. Report every fold plus compounded contiguous
folds. No fitting. No decision if required data missing, withhold affected
fold and combined score. No substitutions.

At UTC open D use through D−2 close (modeled known one minute after
the bar ends). Liquidate at final scheduled close. Charge 25 bp taker
both ways with 5 or 10 bp adverse prices. No maker fills. Buy fees in
crypto, sell fees USD. Floor net receipts to nine crypto or six USD places,
minimum $10 trade, retain and mark dust. Hold buys once. Binary long
rules are strict close above prior 150 closes (BRK150), seven-day gain
above 20%, positive nine-day change, SMA20 above SMA100, and close
above previous 20 highs until below previous 10 lows (flat at reset).
Vol trend uses SMA rule, daily target min(1, 40% / trailing 20-return
annualized sample volatility), full at zero volatility. Floor weights
to bp. No leverage. Size from pretrade open NAV. Classify days from
lagged 60-day return above +15% bull, below −15% bear, else chop.
Daily marked returns, sample volatility and zero-rate arithmetic Sharpe
annualized on 365, positive-day fraction, peak drawdown magnitude,
sum absolute executed notional over pretrade NAV. Regime returns compound
only assigned days. Retrospective pseudo-OOS, no prospective claim.

## Files and evidence

scripts/benchmark519/ contains acquisition, offline computation and tests.
docs/research/real-btc-eth-benchmark.md records aggregate results.
docs/specs/FLEET-519.md records this protocol. Keep raw pages and exports
private. No qualification, broker, service, launch or spend authority.
