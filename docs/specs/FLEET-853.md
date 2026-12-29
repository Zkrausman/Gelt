---
ticket: FLEET-853
issue: 717
base: bad1bc7d65264975cedf588ad4bbd56711867177
scope: Tier 1 offline synthetic options portfolio guard
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
options_live_unlock_usd: "2500.00"
live_allocated: "0.00"
evidence: synthetic
---

# Options portfolio guard

```sh
gelt-shadow-fleet -op options-portfolio-guard \
  -fixture /private/inputs/synthetic.json -close-dte 2 \
  -out /private/reports/guard.json -markdown /private/reports/guard.md
```

Only the fixture is required after the operation. Use clean absolute paths
outside repositories with owned 0700 parent directories. The reader opens
an owned, single-link 0600 regular file of at most 8 MiB with O_NOFOLLOW.
The two optional outputs are individually create-only 0600 files. JSON
publishes first and can remain if Markdown publication fails. Successful
stdout contains the same compact JSON plus LF. Invalid evidence fails the
command without a report, including when a late observation is invalid.
This operation has no collection, account, order or qualification path.

## Fixture and decisions

Use the [synthetic roll fixture](FLEET-847.md) with 1–256 consecutive
NYSE sessions. Include the five exact status and lock fields above,
`synthetic: true`, positive decimal strings for `initial_cash_usd` and
each requested IBIT, QQQ or SPY spot in `spots`. The optional `sides`
map covers exactly those roots, for example
`{"IBIT":"debit","QQQ":"credit","SPY":"debit"}`. Omitting it selects
credit for every root. All quoted symbols must belong to requested roots
and have explicit standard terms in `contract_terms`, each with
`{"multiplier":"100","deliverable_shares":"100","adjusted":false}`.

Each element of `observations` has a canonical UTC RFC3339Nano `at`
during New York session hours, including early closes. Supply at least
two strictly sorted compact OCC rows in `quotes`, each with `symbol`,
decimal strings `bid` and `ask`, and canonical UTC `timestamp`. Future
quotes invalidate the tape. Stale, zero or crossed quotes cannot price
legs. Reuse [FLEET-850](FLEET-850.md) selection for one candidate per
flat root at 14–45 calendar DTE. Choose the narrowest jointly priceable
adjacent vertical, then lowest debit, then collector order. Buy at ask
and sell at bid for one contract per leg.

Process all held spreads first. Keep the original legs through the last
NYSE session on or before expiry minus `-close-dte` (2–44, default 2).
Require a future deadline at entry. Refuse missing held marks, impossible
favorable marks and closes outside funded payoff bounds. A closing root
can reenter the following session. At tape end, any position before its
deadline retains its full collateral. Evaluate flat roots in lexical order.

* PASS records an admission or a forced close.
* HOLD keeps an occupied root or indicates no eligible pair.
* REJECT denies a candidate for insufficient cash or excess aggregate
  collateral. Its quoted amounts remain visible and consume no cash.

The snapshot shows the most restrictive decision, with REJECT taking
precedence over HOLD and HOLD over PASS. A valid refusal is a successful
diagnostic. No verdict authorizes trading.

## Accounting and sample output

Recompute the gross collateral cap after all due closes and before
each session’s admissions. It equals exactly 15% of settled capital
(initial cash plus cumulative closed P&L). Open premiums and unrealized
marks cannot fund new positions. Use
`money.Decimal` throughout. Reserve $0.655 per leg per crossing, or $2.62
round trip. Debit reserves 100 × natural debit plus fees, equal to maximum
loss. Credit reserves 100 × strike width plus fees. The opening premium
reduces maximum loss and stays segregated until close. At close release
the reserve and add long bid less short ask times 100, minus signed entry
cost and all four fees. Every snapshot reconciles free cash plus gross
open collateral to initial cash plus cumulative closed P&L. Free cash
stays nonnegative and at most one spread per root can remain open.

The `gelt.options.portfolio_guard.v1` report binds the fixture bytes by
SHA-256 and carries the exact locks, fee, initial cash, close DTE and
chronological `snapshots`. Each snapshot contains the current cap, account totals and
root-ordered `candidates`. Each priced decision includes both OCCs, the
deadline and entry amounts. Close rows add actual DTE and net P&L.

The $500 CLI fixture offers two $0.50-wide calls at $0.16 credit each.
Combined maximum loss is $73.24. Combined gross collateral is $105.24,
above the $75 limit. Selected output fields follow.

```json
{"snapshots":[{"collateral_cap_usd":75,"at":"2025-02-07T15:30:00Z",
 "verdict":"REJECT","open_count":1,"gross_collateral_usd":52.62,
 "open_max_loss_usd":36.62,"free_cash_usd":447.38,"closed_pnl_usd":0,
 "candidates":[{"root":"QQQ","verdict":"PASS","reason":"admitted"},
 {"root":"SPY","verdict":"REJECT","reason":"collateral_cap"}]}]}
```

In the loss regression, $701.60 initially funds both spreads exactly.
Closing each for a $36.62 loss leaves $628.36. The cap drops to $94.254
on the close date and only one new $52.62 spread fits the next session.

## Changed files and evidence

* `internal/options/portfolio_guard.go` and `portfolio_guard_test.go`
  implement and test gross funding, exact boundary comparisons, original
  legs, deadline rollbacks, capital reuse and invalid evidence. A mixed $2,100
  fixture reserves $307.86 across three roots under its $315 cap.
* `cmd/gelt-shadow-fleet/main.go`, `options_portfolio_guard.go` and
  `options_portfolio_guard_test.go` wire the operation and exercise child
  dispatch, repeatable output, private publication and refusal paths.
* `docs/specs/FLEET-853.md` documents the contract. All nine focused
  `TestPortfolioGuard` tests passed. The PR records the source identities,
  independent review and verification results.
