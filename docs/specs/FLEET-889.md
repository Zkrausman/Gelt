---
ticket: FLEET-889
issue: https://github.com/Zkrausman/Gelt/issues/783
tier: 1
evidence: synthetic
tier3_locked: true
owner_btc_floor: "0.000207247"
holdout_accessed: false
---

# Small-account conservation audit

Call `accounting.AuditSmallAccount(snapshots)` on invented Go fixtures.
The only starting assets are $500 strategy cash and 0.000207247 BTC
held separately for the owner. The audit has no transfers, external data,
credential access, orders or authority to change a book.

## Snapshot contract

Supply a nonempty chronological slice of `SmallAccountSnapshot` values.
Each must have `Tier3Locked` set. Times compare as UTC instants. Each
snapshot includes only new fills after the previous snapshot through
its own timestamp, inclusive at the upper end. Equal fill times preserve
input order. IDs are unique across all assets and snapshots.

Each `StrategyPosition` supplies a strategy quantity and positive USD
mark. Include every open asset exactly once. Flat positions may be
omitted. The synthetic ETF symbols are GLD, QQQ, SMH, TLT, XLE and SPY.
Crypto uses BTC/USD and ETH/USD. The auditor checks both the declared
owner floor and the custody identity
`TotalBTC = OwnerBTC + replayed strategy BTC/USD units`. Owner BTC
never enters lots, exit quantities, dust, equity or breaker calculations.

The ledger records USD fees once per execution. The audit checks the
cumulative `Fees` field and reconstructs cash after each fill, including
intermediate debits within a snapshot. Every balance must preserve $50.
The ledger starts flat in each symbol, retains the original lot selection
rules and independently checks realized plus unrealized P&L. At each mark
both identities must hold exactly.

- `TotalEquity = Cash + ETFValue + CryptoStrategyValue`
- `TotalEquity = 500 + sum of per-asset ledger TotalPnL`

All arithmetic uses `money.Decimal`. Set both `AccountFill.Requested` and
`LotStep` to zero for an exact execution. To record truncation, supply a
positive step and an original quantity. Executed units must be a positive
integer multiple of the step with `0 <= Requested - Quantity < LotStep`.
A sell request must fit strategy inventory even before truncation. Only
executed units affect the book. No cash or position tolerance carries
forward. These checks assume fill prices, USD charges and marks are
supplied fixture facts. They cannot establish the correctness of a fee
schedule or detect a charge already inflated in the original fill.

## Reading a report

`Verified` counts complete snapshots. A non-nil `Violation` stops the
audit at the first error with a typed code, zero-based snapshot index
and applicable asset and execution ID. An empty input fails at index 0.
Only verified snapshots contribute risk observations. `BreakerAt` lists
every index at or below $425. `Dust` lists each positive crypto position
worth strictly less than $10 at its mark, independently per symbol.
A valid book can have both flags. Neither flag simulates an order.

The synthetic test uses $225 per sleeve including $1 per opening fill.
A partial BTC sale adds $209 less $0.50 to cash. The last snapshot
changes marks without adding a fill.

| Index | Cash USD | ETF USD | Strategy crypto USD | Equity USD | Observations |
|---|---:|---:|---:|---:|---|
| 0 | 50 | 224 | 224 | 498 | Reserve exactly met |
| 1 | 258.5 | 156.5 | 10 | 425 | Breaker |
| 2 | 258.5 | 156.5 | 9.9999999999 | 424.9999999999 | Breaker and BTC/USD dust |

## Scope and verification

- `internal/accounting/ledger.go` and `ledger_test.go` share the signed
  fee-inclusive cash calculation and check one fee across multiple lots.
- `internal/accounting/small_account_conservation.go` and
  `small_account_conservation_test.go` implement and exercise the public
  audit entry point. Imports stay within the standard library and
  `gelt/internal/money`.
- `docs/specs/FLEET-889.md` records the audit contract and evidence.

Go 1.26.12 with `GOMAXPROCS=2` on the synthetic fixtures gave these
uncached results. The architecture suite scans the repository separately
from the accounting unit tests.

```text
go test -p 2 -count=1 ./internal/accounting/...
ok  gelt/internal/accounting  0.014s

go test -race -count=1 -p 2 ./internal/accounting/... ./test/archcheck/...
ok  gelt/internal/accounting  1.089s
ok  gelt/test/archcheck       6.123s
```
