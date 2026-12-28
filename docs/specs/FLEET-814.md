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

Replay a single entry cohort with the offline operator. The indicative
feed makes no claim about OPRA coverage, liquidity or actual fills.
Every report carries the locks above, even with $2,500 or more in
synthetic cash. This operation has no collection or broker mode.

```sh
gelt-shadow-fleet -op options-forward-ledger \
  -dir /private/day1 -dir /private/day2 \
  -roots SPY,QQQ,IBIT -spots SPY=101,QQQ=101,IBIT=101 \
  -cash 500 -fee 0.655 -close-dte 2 -out /private/results/ledger.json
```

## Input and ordering

Supply 2–256 consecutive NYSE sessions within the pinned 2025–2027
calendar. Directories are ordered as supplied. Each may contain one
day or an unordered set sorted by observation time. Duplicate dates,
reversals between directories, gaps and non-sessions fail. Use clean
absolute private directories outside repositories and single-link 0600
files. Supply one `-observed-at-file` per directory for intraday data.
Each line maps `<sha256>.json=YYYY-MM-DDTHH:MM:SSZ` with optional
canonical fractional seconds. Without sidecars, all clocks are UTC
midnight. File metadata and wall time never supply observations.

Each filename is the lowercase SHA-256 of the exact collector bytes
plus `.json`. A file has at most 8 MiB and a tape at most 128 MiB.
The following illustrates the compact field order. Omit the final LF.

```json
{"utc_date":"2025-02-07","feed":"indicative","quotes":[{"symbol":"SPY250221C00100000","bid":"1.40","ask":"1.50","timestamp":"2025-02-07T00:00:00Z"},{"symbol":"SPY250221C00105000","bid":"1.00","ask":"1.05","timestamp":"2025-02-07T00:00:00Z"}]}
```

Require unique ascending compact SPY, QQQ or IBIT OCC symbols with
1–45 calendar days left. Quotes have positive decimal prices, bid at
most ask, and a canonical UTC timestamp on the session date, at most
15 minutes old and never in the future. Reject schema aliases, unknown
keys, duplicate fields, altered bytes and wrong digests. Each session
records its hash. The tape SHA-256 covers chronological lines of
`<sha256>.json=<canonical UTC observation>` including each LF.

## Accounting and fail-closed behavior

On day one, consider roots in lexical order. Take the least costly
affordable adjacent call or put vertical per root at 14–45 DTE, with
the nearer strike long. Break ties by collector order. Skip ineligible
roots and reject an empty cohort. Reserve the debit plus four fees
within the smaller of $250 and starting cash. Never substitute legs
or reenter. Use one contract per leg and a 100-share multiplier.

- Pay long ask minus short bid on entry. Value and sell at long bid
  minus short ask. Charge the exact per-leg fee twice on each fill.
  Realized P&L includes incurred fees. Open unrealized P&L is the
  liquidation value less debit. Cash includes the two exit fees held
  in reserve. Cash plus basis equals initial cash plus realized P&L.
  A negative natural credit is a signed mark or closing debit. Settle
  due credits first, then fund debits from free cash. Insufficient free
  cash leaves an explicit hold without consuming another exit reserve.
- Crossing drag is 50 times the sum of both quoted widths per filled
  side. Divide cumulative dollars by total entry debit and multiply
  by 10,000 for bps. This diagnostic never sets a fill or reduces P&L
  twice. Keep exact decimals, encoding recurring quotients as fractions.
- Require `close_dte` from 2 through 44. Close on the last exchange
  session on or before expiry minus that many calendar days. Require
  a future safe close date at entry. Only closes at exactly two DTE
  increment `flattened_at_dte_2_count`. Earlier tape ends leave open
  positions marked.
- A missing, stale, crossed or zero held quote or invalid vertical
  latches `UNRESOLVED_HOLD` for that pair. Its event has null prices
  and null unrealized P&L. Preserve open risk and exit reserve, leave
  aggregate unrealized P&L and equity null, and continue independent
  exits. Never infer settlement, release or recovery from a later day.
  The CLI publishes this locked receipt and exits 1. Invalid provenance,
  entry markets and malformed input fail without publishing.

Write identical compact JSON plus LF to a fresh 0600 report in a
separate 0700 directory and to stdout. The atomic rename refuses
existing destinations. A successful reconciliation exits 0.

## Changed files and verification

- `internal/options/forward_ledger.go` and `forward_ledger_test.go`
  implement and test the exact book, deadlines, digests and holds.
- `cmd/gelt-shadow-fleet/operator.go`, `options_forward_ledger.go` and
  `options_forward_ledger_test.go` wire and exercise the offline CLI.
- `docs/specs/FLEET-814.md` records the contract and evidence.

The three-root fixture debits $150, realizes $67.14 after $7.86 in
fees and records $60 of crossing drag (4,000 bps). A separate missing
leg fixture preserves $250 in open risk and returns a locked receipt.

The focused synthetic engine tests and repository build passed on
Go 1.26.12. Reproduce the ticket checks from the checkout root under
the shared Go test lock. The PR records final command results.

```sh
go test -race -p 2 ./internal/options ./cmd/gelt-shadow-fleet ./test/archcheck
go vet -p 2 ./internal/options ./cmd/gelt-shadow-fleet
```
