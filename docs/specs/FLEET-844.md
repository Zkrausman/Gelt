---
ticket: FLEET-844
issue: 700
scope: Offline synthetic lowvol-capped-core versus Paper comparison
tier3_locked: true
route: ROUTE_SHADOW_ONLY
status: NOT_QUALIFIED
owner_btc_floor: "0.000207247"
---

# Barbell shadow and Paper comparison

Run `gelt-execsim -barbell-paper-parity fixture.json` with this exact
synthetic suite selector. Append `--markdown` for a table instead of JSON.

```json
{"schema":"gelt.synthetic.barbell_paper_parity.v1","tier3_locked":true,"suite":"full","mock_lookup_prefix":"https://paper-api.alpaca.markets/v2/orders:by_client_order_id?client_order_id=","mock_submit":"https://paper-api.alpaca.markets/v2/orders"}
```

The keys are ordered. For the cash control, use `"suite":"cash"` and omit
both mock fields. The full fixture supplies two in-process transcript labels.
The existing script validates the exact Paper origin, operation and order ID
before dispatch to its private RoundTripper. Whitespace is allowed. The reader opens a
single-link regular file up to 4 MiB with no symlink traversal, including
parents. Unknown fields, duplicated keys, malformed input or unsafe evidence
fail without a report. The selector cannot supply external histories,
accounts, journal paths, broker replies or expected results.

## What the verdict means

The full suite returns **DRIFT and a nonzero exit** on the current engines.
An exact comparison can detect disagreement without changing either model.
The separate `cash` suite covers four flat observations and no fills.
Its MATCH applies only to that control. Neither suite qualifies a strategy.

For example, a $225 GLD buy at $100 with an unchanged mark debits 5 bp
inside the shadow budget. The Paper publisher rejects ETF fees. The exact
first-row comparison for the rotation sequence includes these fields.

```json
{"sequence":"rotation","shadow_equity":"333425/667","paper_equity":"500","paper_minus_shadow_usd":"75/667","drift":["equity"]}
```

Shadow also funds crypto fees within its budget while Paper deducts a
base-asset buy fee. A Paper rotation waits for confirmed sale proceeds.
A shadow $300 crypto cap can produce a $225 Paper target. No adjustment,
tolerance or waived discrepancy converts those observations to a match.

## Sequence contract

Each sequence starts with $500 virtual cash and the owner's BTC segregated
from strategy holdings. Flat synthetic pre-roll, the prior Friday ETF
close and Sunday crypto close feed a Monday, July 14, 2025 bootstrap
and four comparisons on July 15–18. Paper consumes only the completed
prior-day receipt at its exclusive UTC boundary (`as_of`). On that date,
Paper marks and fills at the synthetic open, 13:30 UTC for the ETF session.
Wednesday's breaker check runs at 21:00 UTC with that day's mark. Thursday's
13:30 UTC open is the first eligible sale. The independent benchmark
replays through the same session as the Paper mark. Its outputs never enter
the Paper planner. Differences caused by receipt timing remain visible.

| Sequence | Observation |
|---|---|
| cash | Flat control |
| rotation | GLD to TLT, including the deferred replacement |
| crypto | BTC exit, then ETH entry |
| reserve | Concurrent ETF and BTC entries leave exactly $50 |
| reweight | InvVol changes the budgets after a profitable GLD exit |
| breaker | $425 off-hours Paper mark, NYSE deferral, next open sale |
| dust | Sub-$10 BTC sale blocked until recovery |

The capped-core forward exposes exact equity, caps, reserve, symbols and
breaker state. It does not expose individual fills, fee totals, BTC units
or available inventory. Compare equity before wire rounding, both held
symbols, emitted intent targets and the latch. The Paper planner consumes
the shadow receipt, so the target and breaker checks include its response
to that receipt. During a halt, the planner also sees the same account and
latch with the flat control's active receipt to isolate the Paper breaker.
No intent means no independent Paper target observation.
The independent synthetic account and publisher must reconcile cash,
fees, inventory and equity. Paper-only boundary probes test $99.99/$100
ETF and $149.99/$150 crypto entries, $9.99/$10 sales, and reserved BTC in
both total and available units. These checks cannot establish equality
of unexposed shadow fields.

Each sequence has a fresh temporary journal. Simulate and PublishFills use
only scripted in-process RoundTripper lookups and submissions. Actual
published budgets carry forward between bars. No broker, credential,
historical tape, network, runtime service or spending authority is used.

## Files and verification

- `internal/barbellpaper/shadow_parity.go` and `shadow_parity_test.go`
  implement the comparison and exact first-fill and sequence regressions.
- `cmd/gelt-execsim/main.go`, `barbell_paper_parity_cmd.go` and
  `barbell_paper_parity_cmd_test.go` cover dispatch, safe fixture input,
  deterministic output, error exits and invalid files.
- `docs/specs/FLEET-844.md` records the synthetic contract and limitations.

The compiled CLI returned 1 for full (24 of 28 rows differed, including
target and holdings differences) and 0 for cash (four matches).
The focused tests reproduced the exact GLD difference and checked stable
JSON and Markdown, unsafe file rejection and cancellation.
