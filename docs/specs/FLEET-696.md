---
title: "FLEET-696 — Daily low-volatility ETF selection with capped crypto entries"
status: implemented
scope: offline synthetic verification
---

## Contract

`ReplayWithLowVol(etf, crypto, mode)` pairs Batch 14's `macro6_lowvol_60`
with Batch 15's `crypto_55_20_volcap` as in Batch 17 at zero lag. Both
`Audit` and `EnforceBreaker` use the existing three cost tiers, $225 per
sleeve, $50 reserve, combined audit and terminal liquidation checks.

At each ETF open i, only the preceding 121 closes are eligible. Despite the
strategy name, gain uses 120 sessions, `close[i-1]/close[i-121] - 1`.
For the last 20 completed simple returns, population variance is
`(20 * sum(r²) - sum(r)²) / 400`. The largest exact `gain² / variance`
wins among GLD, QQQ, SMH, TLT and XLE. Alphabetical order settles ties.
Missing history, invalid closes, nonpositive gain or nonpositive variance
make a candidate ineligible. An empty selection means cash. Replay still
rejects malformed tapes through the shared parser.

## Implementation and boundaries

- `internal/barbell500/lowvol.go` computes the daily schedule once. Each
  local ETF book rebalances on that session with only the winner available.
  The existing selector rechecks positive gain. Execution, fees, marking,
  the crypto entry cap and breaker behavior use the shared replay helpers.
- `internal/barbell500/lowvol_test.go` covers exact scores, invalid history,
  window edges, SPY exclusion, ties, an 18-place ranking difference, combined
  equity, the crypto veto and permanent breaker enforcement.
- `docs/specs/FLEET-696.md` records the opt-in contract and verification.

No default replay, qualification or manifest edits. The pinned manifest
SHA-256 is `f8dc7ebcc28402ba84a7468745372b15ec39246bcbeff9ec971165ea3b401069`.
The helper retains `ROUTE_SHADOW_ONLY` and `tier3_locked: true` and adds no
network or data access.

## Verification

Four synthetic tests passed with `go test -p 2 ./internal/barbell500 -run LowVol`.
Python Fraction vectors matched the Go scores and final audit equity at
all three fee tiers. The enforced case halts, flattens GLD on the next
open and refuses subsequent entries. No market data or Holdout was used.

`go test -race -p 2 ./internal/barbell500/... ./test/archcheck/...` passed
including unchanged parity, breaker, qualification and volatility-cap tests.
Go vet, build, new-issue lint and text-mode govulncheck passed on Linux.

Full standard and race suites passed on Go 1.26.12 with two workers under
the shared test lock. A local `-exec` wrapper set `TMPDIR=GOTMPDIR` for the
ai, aistage1 and shadow test binaries to align child fixture roots. Every
package ran with its original assertions.
