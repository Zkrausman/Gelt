---
ticket: FLEET-628
base: f47f8bf8b4b16b9af6c83d1148d312965f7c7e30
scope: offline sandbox trade journal
activation: false
---

# Exact sandbox trade records

## Scope and files

- `pkg/store/sqlite.go` uses `money.Decimal` for quantity, execution price
  and realized PnL. New journals declare all three columns `TEXT NOT NULL`.
  The writer binds each value's canonical string.
- `pkg/robinhood/sandbox.go` uses `amountUSD.Quo(quantity)` for positive
  quantities. This is the exact division method in `internal/money`.
  Nonpositive quantities keep a zero price. Sandbox realized PnL stays zero.
  Only the legacy `OrderResult` fields receive float conversions.
- `pkg/store/sqlite_test.go`, `pkg/robinhood/sandbox_test.go`,
  `pkg/robinhood/edge_test.go` and `pkg/portfolio/rebalancer_test.go`
  exercise synthetic journals, the sandbox entry point and portfolio weights.
  This spec is the only other file changed.

## Compatibility

SQLite would coerce numeric strings back into binary floats in an existing
`REAL` column. The store detects that schema on open and binds canonical
UTF-8 bytes (SQLite BLOB) for new writes there. This leaves historical
rows, IDs and schema untouched. Both representations scan into strings.
Previously rounded data cannot recover lost precision.

The legacy portfolio query still uses SQLite `SUM(realized_pnl)` and a
floating-point weight. Its mixed-row regression covers finite decimal PnL.
That aggregate cannot interpret rational strings such as `1/3` as fractions.
The sandbox only produces such quotients for price, which the query ignores.
This change does not make portfolio aggregation exact.

## Evidence

On Linux with Go 1.26.12, the baseline `TestArchitecture` reported five M2
findings including three assignments in `ExecuteSandboxOrder`. The focused run

```sh
go test -p 2 -race -count=1 -v ./pkg/store/... ./pkg/robinhood/... ./pkg/portfolio/... ./test/archcheck
```

passed with M1=0, M2=2, W=0, 17=0 and `new=[]`. The two remaining M2
findings are in `RiskConfig`. The existing L count stayed at one.

The sandbox test closes the writer before reopening the synthetic journal.
It checks exact notional conservation for whole, high-precision and recurring
fills, including three units at `1/3` for one dollar. The store test checks
`9007199254740993.01`, a 19-place price and signed PnL under both schemas,
then checks a legacy row and a mixed-row sum. No account journal is required.
