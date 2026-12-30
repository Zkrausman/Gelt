---
ticket: FLEET-866
issue: 744
scope: Offline confirmed-cycle Paper fill audit
tier3_locked: true
activation: false
---

# Measure unfinished exposure separately from execution drift

After the mock journal has settled through `--reconcile-fills`, run

```sh
gelt-barbell-paper --audit-paper-drift shadow.jsonl --confirmed-cycle /absolute/private/journal
```

Supply the shadow comparison for the latest confirmed cycle. The ordinary
two-file drift command still accepts strict price/fee rows, which have no
quantity or intended amount. The reconciliation summary, historical digests,
`paper.jsonl` and soak schemas stay byte-compatible.

## Receipt

The JSON object retains the observer's price/fee fields and 10 bps gate.
It adds these decimal strings for the current cycle, summing gross orders
across sleeves without netting buys against sells.

| Field | Calculation | Same-price partial |
|---|---|---:|
| `intended_notional_usd` | Sum of bound order targets T | 225.00 |
| `filled_notional_usd` | Sum of confirmed exposure F | 224.00 |
| `unfinished_notional_usd` | T − F | 1.00 |
| `exposure_completion_bps` | 10000 × F / T | 9955.56 |
| `exposure_shortfall_bps` | 10000 × (T − F) / T | 44.44 |

A notional buy uses its submitted dollars and cumulative filled quantity
times average fill price. For quantity orders, multiply both ordered and
filled quantities by the frozen limit price or, for a market sale, the
opening position mark. This measures units completed independently of price
improvement. Fees affect settlement and the observer's fee comparison only.
All arithmetic uses `money.Decimal`. Dollars preserve sub-cent amounts and
only displayed basis points round to two places. Neither ratio drives a gate.

Under the journal lock, reuse plan binding, terminal lookup fixtures, balance
reconciliation, history, identity uniqueness and projection checks. Require
confirmed settlement, installed closing balances and projections, and no
outstanding buy claims. Count each final cumulative quantity once. Never
infer fills from acknowledgements, earlier polls, requested quantities or
the shadow. Refuse overfills per order before aggregation. No journal writes,
repair or release occur in audit mode. A zero-fill cycle reports the full
shortfall and returns the observer's fail-closed error with zero matches.
There is no valid price KPI on that error path.

## Files and evidence

- `internal/barbellpaper/exposure.go` and `publisher.go` implement the
  read-only audit. `publisher_test.go` and `publish_drill_test.go` cover exact
  fills, zero fills, interruption, replay, multiple sessions, limit price
  improvement and amounts $0.0000000000001 below and above $225.
- `cmd/gelt-barbell-paper/main.go` and `reconcile_fills.go` dispatch the
  audit. `reconcile_fills_test.go` verifies the table with 2.24 units at
  $100, matched 25 bps fees and 0 bps drift. It also exercises zero fills,
  self-comparison refusal and unconfirmed settlement.
- `docs/specs/FLEET-866.md` records the contract and checks.

All evidence is synthetic. The $425 breaker, $50 reserve, 0.000207247 BTC
owner floor, Tier 3 lock, execution and transport remain unchanged.

## Local verification

Go 1.26.12 passed the focused race run for `./internal/barbellpaper`,
`./cmd/gelt-barbell-paper` and `./test/archcheck`, focused vet for both
changed packages, the full race suite (60 packages), full vet and build.
The new-findings lint gate (v2.15.0) reported zero issues and govulncheck
(v1.10.0) reported no vulnerabilities. The 32 diff-guard fixtures, 122
datalake, intake and stats tests and 103 frozen paper2agent tests passed.
Go checks used the shared heavy-test lock, two-way package parallelism and
a disk build scratch directory. Test processes used the standard temporary
directory for private fixture paths.

The non-race suite passed in four groups after the single invocation was
terminated by signal 143. The groups covered cmd and deploy, internal,
shadow_e2e, and pkg, research and remaining test packages.
