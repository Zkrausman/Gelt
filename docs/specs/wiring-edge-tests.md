---
ticket: FLEET-615
title: Offline wiring boundaries and replay determinism
scope: Tier 1 synthetic replay tests
activation: false
status: draft
---

# Wiring edge tests

`internal/wiring/edge_test.go` adds four top-level tests and nine named
subtests. This note is the only other changed file. The tests generate
paired daily bars, reuse the committed synthetic manifests under
`test/shadow_e2e/testdata/manifests`, and write only to temporary directories.

- `TestReplayInputEdges` covers an empty file, zero bars, an unpaired bar,
  a missing tape and a missing manifest directory. Rejected runs return
  no states, console or summary and publish no reports.
- `TestLedgerEdges` rejects missing and recurring drawdowns, retains an
  exact 18-place drawdown and rejects a fill whose simulated slippage
  differs by 0.000000000000000001 USD.
- `TestPortfolioEdges` permits an exact 5% daily loss and trips just beyond
  it. The governor marks the reserved 0.000207247 BTC once. It accepts
  liquidation of the strategy lot and rejects a sale of one billionth
  more without replacing the book.
- `TestReplaySummaryEdges` runs the public replay twice in separate roots.
  It checks cash plus basis against initial capital plus realized P&L,
  and cash plus marked holdings against equity using exact rationals.
  Returned and published summary bytes match across both runs. The test
  checks 18-place amounts, fee and dust reconciliation, hypothetical
  equity excluding the owner lot, and absence of scientific notation.
  Wall-clock diagnostics are outside the comparison.

## Verification

On Go 1.26.12 against base `f45c638`, with the linked-worktree Go settings
and two workers, both checks passed.

- `go test -p 2 -race -count=1 ./internal/wiring/...` passed in 3.706s
  (five top-level tests including the existing summary test, nine subtests).
- `go test -p 2 -v -count=1 ./test/archcheck/...` passed in 0.313s
  with M1=0, W=0, 17=0 and zero new islands. M2=5 and L=1 remain.

The tests exposed no contract discrepancies. Production code is unchanged.
