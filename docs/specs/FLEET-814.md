---
ticket: FLEET-814
issue: 640
scope: Offline forward debit spread ledger for synthetic indicative chains
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
options_live_unlock_usd: "2500.00"
live_allocated: "0.00"
---

# Forward options reconciliation

Replay one synthetic cohort offline. Indicative quotes cannot establish OPRA coverage, liquidity or actual fills.
All locks remain in force even at or above $2,500. The operator has no collection or broker mode.

```sh
gelt-shadow-fleet -op options-forward-ledger \
  -dir /private/day1 -dir /private/day2 \
  -roots SPY,QQQ,IBIT -spots SPY=101,QQQ=101,IBIT=101 \
  -cash 500 -fee 0.655 -close-dte 2 -out /private/results/ledger.json
```

## Input and ordering

Use 2–256 consecutive NYSE sessions on the pinned 2025–2027 calendar. Supply directories in order. Each is sorted
by observation. Duplicates, reversals, gaps and non-sessions fail. Use clean absolute private paths outside repositories
and single-link 0600 files. For intraday data give one `-observed-at-file` per directory. Each line is
`<sha256>.json=YYYY-MM-DDTHH:MM:SSZ` with optional canonical fractional seconds. Otherwise use UTC midnight.

Name each snapshot by the lowercase SHA-256 of its exact bytes plus `.json` (8 MiB per file, 128 MiB total).
Use this compact field order with no final LF.

```json
{"utc_date":"2025-02-07","feed":"indicative","quotes":[{"symbol":"SPY250221C00100000","bid":"1.00","ask":"1.50","timestamp":"2025-02-07T00:00:00Z"},{"symbol":"SPY250221C00105000","bid":"1.00","ask":"1.05","timestamp":"2025-02-07T00:00:00Z"}]}
```

Require unique ascending compact SPY, QQQ or IBIT OCC symbols with 1–45 calendar days left. Quotes have positive decimal
prices, bid at most ask, and a canonical UTC timestamp on the session date, at most 15 minutes old and never in the future.
Reject schema aliases, unknown keys, duplicate fields, altered bytes and wrong digests. Each session records its hash. The
tape SHA-256 covers chronological lines of `<sha256>.json=<canonical UTC observation>` including each LF.

## Accounting and fail-closed behavior

In lexical root order, buy the cheapest funded adjacent call or put vertical on day one at 14–45 DTE, nearer strike long.
Break ties by collector order. Skip ineligible roots and reject an empty cohort. Limit combined debits and all four fees per pair
to the lesser of $250 and initial cash. Use one 100-share contract per leg. Never substitute legs or reenter.

- Pay long ask minus short bid. Mark and exit at long bid minus short ask. Unrealized P&L equals mark less debit.
  Realize two exact per-leg fees per fill. Cash includes reserved exit fees. Cash plus basis equals initial cash plus
  realized P&L. Settle closing credits first. Hold any debit that free cash cannot fund without touching other reserves.
- Crossing drag is 50 times both quoted widths summed per fill. Divide total drag by total debit and multiply by 10,000
  for bps. Never deduct drag twice. Keep decimals exact and encode recurring quotients as fractions.
- Require `close_dte` 2–44. Close on the last session on or before expiry minus that many calendar days. Require a
  future close session at entry. Only two-DTE exits increment `flattened_at_dte_2_count`. Early tape ends retain marks.
- Missing, stale, crossed or zero held quotes or an invalid vertical latch `UNRESOLVED_HOLD`. Keep risk and reserves,
  null the event prices and unrealized P&L, and null aggregate unrealized P&L and equity. Continue independent exits.
  Never infer release or recovery. Publish the locked receipt and exit 1. Malformed inputs and invalid provenance
  or entry quotes fail without publication.

Write identical compact JSON plus LF to stdout and a new 0600 file in a separate 0700 directory.
Atomic publication refuses existing destinations. Successful reconciliation exits 0.

## Changed files and verification

- `internal/options/forward_ledger.go` and `forward_ledger_test.go` implement and test reconciliation.
- `cmd/gelt-shadow-fleet/{operator,options_forward_ledger,options_forward_ledger_test}.go` wire and test the CLI.
- `docs/specs/FLEET-814.md` records the contract and evidence.

The example pays $50 and marks at −$5, giving −$55 unrealized P&L. The signed mark also preserves selection over
an $80 alternative. The three-root fixture realizes $67.14 after $7.86 in fees on $150 debit with $60 drag (4,000 bps).
The missing-leg fixture keeps $250 in open risk. Focused engine tests passed on Go 1.26.12.
Run the ticket checks under the shared Go lock from the checkout root.

```sh
go test -race -p 2 ./internal/options ./cmd/gelt-shadow-fleet ./test/archcheck
go vet -p 2 ./internal/options ./cmd/gelt-shadow-fleet
```
