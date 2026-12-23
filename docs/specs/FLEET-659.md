---
ticket: FLEET-659
base: a569934cd141f6ad15031ba02a1a679c5a74a91c
scope: offline option route previews with invented quotes
tier3_locked: true
options_live_unlock_usd: "2500.00"
activation: false
---

# Shadow option book

Use the existing offline `gelt-lifecycle -route-plan` with the simulated
v2 policy and a synthetic replay fleet. In the positions fixture attach
`options` to a digest-bound sleeve with empty `units`. The lifecycle receipt
must remain in `shadow_active`, with no allocation or prior flatten token.
The final observation must match the preview clock. Each preview replays
the supplied history from scratch. No balances carry between invocations.

Example option field for a 2026-01-07T00:00:00Z preview

```json
{
  "cash_usd":"500", "entry_spot":"101", "contracts":2,
  "fee_per_leg_contract":"0.65", "close_dte":2,
  "frames":[
    {"at":"2026-01-05T00:00:00Z",
     "long":{"occ":"ABC260109C00100000","bid":"2.90","ask":"3.10","available":2},
     "short":{"occ":"ABC260109C00105000","bid":"1.10","ask":"1.20","available":2}},
    {"at":"2026-01-07T00:00:00Z",
     "long":{"occ":"ABC260109C00100000","bid":"2.90","ask":"3.10","available":2},
     "short":{"occ":"ABC260109C00105000","bid":"1.10","ask":"1.20","available":1}}
  ]
}
```

## Contracts and accounting

- `internal/options/book.go` accepts a compact or six-column padded
  uppercase alphanumeric OCC root beginning with a letter, a valid 20YY
  calendar date, C or P and eight positive strike digits in thousandths.
  Keep the same contract strings throughout the tape. Omit the short leg
  for a single long. A vertical uses the same root, expiry and right,
  equal quantities and a strictly nearer-to-spot long strike. Long calls
  have lower strikes and long puts have higher strikes.
- Use positive uncrossed quotes. Pay long ask less short bid at entry,
  receive long bid less short ask at liquidation. Require a positive
  vertical debit below width and liquidation marks in [0, width].
  The maximum modeled premium loss equals net debit times 100 times
  contracts. Fees are additional, expensed per contract on each filled
  leg at entry and exit. Cash plus remaining premium basis equals starting
  cash plus realized P&L. Cash plus marked value also includes unrealized
  P&L. The isolated shadow cash never changes router inventory.
- Supply 1–366 strictly increasing UTC frames. Entry requires sufficient
  paired liquidity and more calendar days to expiry than the configured
  threshold, which must be at least two. The first observed frame at or
  below the threshold forces an exit attempt. An explicit `close:true`
  can trigger an earlier one. Fill only complete pairs up to the lesser
  availability. Zero liquidity or a partial fill keeps the remainder and
  sets `ExitPending`. Retry at each subsequent frame. Invalid quotes or
  an expired unresolved tape fail without a plan. Missing days provide
  no execution evidence. There is no exchange calendar, assignment,
  settlement or assurance against actual early exercise or pin risk.

## Routing and checks

`internal/router/router.go` and `internal/router/options.go` keep the
preview shadow-only with entries halted at the execution boundary.
The existing Small500 threshold adds a capital refusal below 2500 USD
of simulated account equity. The unprofiled router uses its existing
1000 USD account reference. Neither the reserve fraction nor the separate
option book balance can lift the lock. Tier 3 refuses live allocation even
at and above that threshold. Paper is unavailable. The separate capital
tape, default routing, 0.000207247 BTC owner floor and spending gates are
unchanged. No actual account or market data is involved.

`internal/options/book_test.go` and `internal/router/options_test.go`
exercise pricing, paired liquidity, rejected structures, P&L and routing.
`test/archcheck/graph_test.go` classifies options at Layer 2, reached
through the real lifecycle command and router import.

```sh
go test -p 2 ./internal/options/... ./internal/router/... ./test/archcheck/...
```

The focused command passed. A separate credential-free check ran the
built `gelt-lifecycle -route-plan` with temporary replay files and the
example above. At two days to expiry, short-leg availability of 0, 1
and 2 left 2, 1 and 0 spreads open respectively. The partial preview
showed 266.10 USD cash, 200 USD basis and 3.90 USD cumulative fees.
Negative availability returned exit code 1 with an error and no plan.
Every successful preview retained only the owner floor in inventory.
