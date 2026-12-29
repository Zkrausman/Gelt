---
ticket: FLEET-816
issue: 645
base: 3c2277005493b9acf395618017bc2de16dbf2452
scope: Tier 1 synthetic accounting for an optional virtual Paper sleeve
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_materialized: false
---

# Virtual $500 sleeve

A full-size account balance can hide a loss that would stop a $500 strategy.
The planner accepts an optional final `sleeve_budget` field on each frozen
account fixture. Both snapshots in a simulation must agree on this choice.
The following synthetic ledger accompanies one GLD unit marked at $175 and
no other strategy inventory.

```json
{
  "initial_usd": "500.00",
  "realized_pnl_usd": "-24.75",
  "fees_paid_usd": "0.25",
  "positions": [
    {"symbol": "GLD", "qty": "1", "cost_basis_usd": "225.00"}
  ]
}
```

Use quoted decimals and the field order shown. Omit `initial_usd` to start
at $500. Accept positive cent amounts up to $500 and keep the $425 stop
fixed. Report gross realized P&L, cumulative nonnegative USD fees and
the remaining cost of net units excluding fees. For example, buying $150
of BTC with a 25 bp fee paid in BTC leaves $149.625 of basis at the fill
price and $0.375 of fees. Record each fee once. Use an empty positions
array for an empty book.

The fixture supplies the cumulative ledger. Each nonzero account holding
after deducting 0.000207247 BTC must match exactly one ledger row at its
net quantity. Reject duplicates, unknown symbols, unaccounted units,
a reported BTC balance short of the floor, and missing or nonpositive
basis. The account supplies marks and availability. A held quantity still
counts toward equity and cannot be sold while unavailable.

Virtual cash equals initial capital plus realized P&L less fees and open
basis. Negative cash invalidates the fixture. Virtual equity adds the exact
sum of net quantities times account marks. The example yields $250 cash
and $425 equity, even at $99,925 account equity. The plan reports these
pre-trade amounts in `sleeve_budget` and remaining virtual cash after
planned buys in `unspent_cash`.

## Decisions and restart

- At or below $425 halt buys and prioritize flattening. A halted receipt
  independently forces the same action. Evaluate before rounding. The
  existing v1 latch stores the triggering virtual amount at cent precision
  under its original reason vocabulary. The full decimal stays in the plan.
- Reserve $50 of virtual cash once. Across both legs spend at most the
  smaller of the remaining virtual funds and positive account free cash.
  Never count pending sale proceeds. Each target is capped at $225.
  New ETF and crypto orders require $100 and $150 respectively, including
  after limit quantity truncation. The existing NYSE calendar still applies.
- The simulator takes the journal lock and persists the first breach even
  without orders. A rebound alone cannot clear the latch. The existing
  atomic 0600 marker and later confirmed flat settlement rules still apply.
- The private cycle keeps the full opening account for settlement. Its
  digest covers the opening ledger in the receipt's otherwise discarded
  opaque metadata array (`drawdown_episodes`). This is internal replay
  evidence only. Incoming publisher episodes cannot activate a budget.
  Use a separate journal for each mode. A pending source from an external
  journal lacks opening budget proof and holds in budget mode.
- An open cycle requires identical virtual and account cash changes,
  unchanged initial capital and nondecreasing fees before the existing
  terminal fill and account checks can release a claim. The ledger is a
  synthetic snapshot input, not a reconstruction of historical fills.

## Changed files and verification

- `internal/barbellpaper/sleeve_budget.go` defines and validates the ledger,
  values the book, and binds the original budget to mock replay.
- `internal/barbellpaper/plan.go` applies the virtual stop, reserve and
  account ceiling. Omitting the budget keeps the legacy plan encoding.
- `internal/barbellpaper/mock.go` handles both fixture stages under lock.
- `internal/barbellpaper/sleeve_budget_test.go` exercises the public entry
  points with invented balances, marks and in-process lookup replies.
- `docs/specs/FLEET-816.md` records the interface and evidence.

These checks use synthetic fixtures only. No broker contact, activation,
qualification or spending authority follows from the results.

Go 1.26.12 passed all ten `TestSleeveBudget` tests under race detection,
including the exact $425 breach, $425.01 non-breach, $460 restart, both
sub-cent neighbors, a closed ETF session, and an orderless 0600 latch.
A $150 free-cash fixture capped the crypto buy at $150. A one-cent error
in either ledger kept its claim held. The exact net BTC fill released it.

The race runs for `./internal/barbellpaper`, `./cmd/gelt-barbell-paper`,
`./test/archcheck` and `TestFourPillarBarbellChaosSoak` in
`./test/shadow_e2e` passed. `go vet ./internal/barbellpaper` passed.

On the original base `9d2bee93`, all 59 packages passed the ordinary
Go suite. All 225 offline Python tests passed, including 103 Paper2Agent
tests using a temporary Python 3.12 environment. The first full race run
failed in `cmd/gelt-barbell-paper/transport_test.go:166`. The synthetic
`TestTransportRetryBounds` reported “sent after deadline during
authorization”.

The branch fast-forwarded to `3c227700` with an identical five-file patch
before this evidence update. The single authorized full race rerun passed
all 59 tested packages, including the transport test. Both transport files
remain unchanged. The passing rerun does not establish a fix for that
intermittent failure. Repository-wide vet, build, golangci-lint v2.15.0
against the new base and govulncheck v1.10.0 passed. The ordinary and
Python results above belong to the original base.
