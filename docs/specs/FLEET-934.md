---
ticket: FLEET-934
issue: 871
tier: 1
evidence: synthetic
tier3_locked: true
activation: false
---

# M6 small-account conservation

Call `wiring.SummarizeM6` with a chronological slice of `accounting.M6Snapshot`.
The opt-in audit opens with $500 settled, zero strategy holdings and exactly
0.000207247 BTC in separate owner custody. Each snapshot supplies incremental
fills, cumulative fees, complete strategy positions and closing balances.
The owner lot contributes neither sellable units nor strategy equity.

The ETF sleeve accepts XLB, XLC, XLE, XLF, XLI, XLK, XLP, XLRE, XLU, XLV,
XLY, GLD, IEF, TLT, QQQ, SMH, SPY, BIL and SGOV. The crypto sleeve accepts
BTC/USD and ETH/USD. The legacy eight-symbol registry and audit stay unchanged.

## Cash and equity

Only execution cash flows, including fees, change settled cash. It must
remain at least $50 after every fill and at every close. Reported spendable
cash must equal settled cash. Pending dividends and sweeps are separately
nonnegative outstanding balances. Each counts once in closing equity.
A smaller claim on the next snapshot never implies a cash posting.

Both exact decimal identities must hold at each close.

- Equity equals settled cash plus marked ETF and crypto strategy positions
  plus both pending balances.
- Equity equals $500 plus realized and unrealized lot P&L net of fees plus
  both pending balances.

The first violation stops the audit. The summary returns diagnostics and
withholds closing balances on failure. Breaker and dust observations refer
only to verified snapshots. No broker, data feed, orders or activation.

## Files and synthetic checks

- `internal/accounting/m6_conservation.go` implements the opt-in audit.
- `internal/accounting/m6_conservation_test.go` exercises all 21 round trips,
  lot drift on each side, owner custody, invalid symbols, negative claims,
  the lock and legacy parity. With $50 settled, a buy for $0.000000000001
  breaches reserve even when a sale immediately restores closing cash.
- `internal/wiring/m6_summary.go` exposes the read-only summary.
- `internal/wiring/m6_summary_test.go` checks repeated reads and failure
  after a valid prefix. The IEF fixture reconciles $374.75 marked value,
  $50 settled, $0.21 dividend and $0.04 sweep to $425 equity.
- `docs/specs/FLEET-934.md` records scope and expected results.

Run `go test -race -p 2 ./internal/accounting ./internal/wiring` and
`python3 scripts/diff_guard.py "$(git merge-base origin/master HEAD)" HEAD`
on the committed candidate.
