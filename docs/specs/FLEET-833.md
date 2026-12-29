---
ticket: FLEET-833
issue: 677
scope: Offline Paper position reconciliation
risk: high
tier3_locked: true
activation: false
---

# Reconcile post-fee positions without rounding away inventory

The Paper gates applied the nine-place order format to snapshot balances.
A base-asset fee can leave more digits. With synthetic BTC quantity and
availability of `0.0022022470001`, both CLI entry points previously returned
`INVALID_INPUT` before comparing the net position to the sleeve ledger.

## Decimal contract

| Field | Fractional digits |
| --- | --- |
| Snapshot quantity and available units | 1–18 |
| Sleeve-budget position quantity | 1–18 |
| Sell and limit order quantities, limit prices and snapshot marks | Exactly 9 |
| Equity, caps, reserve, initial budget and market buy notional | Exactly 2 |
| Maximum drawdown percentage | Exactly 6 |

Position values are nonnegative plain decimal strings with at most 12
integer digits. The decimal point is mandatory. Reject signs, extra leading
zeros, exponents, non-finite values, whitespace and JSON numbers.
Python accepts equivalent short and padded balances. Go's `positionAmount`
in `internal/barbellpaper/plan.go` expects at least nine snapshot places.
This change only affects Python validation and leaves Go formatting intact.
Existing free-cash and realized P&L, cost and fee rules are unchanged.

Balance arithmetic uses local Decimal precision 50 and traps inexact
results. A mark can contribute 27 fractional digits. An oversized product
that would lose precision causes refusal. The reservation of 0.000207247
BTC leaves exactly 0.0019950000001 BTC in this example. The ledger must
match that full amount. Health deducts the reservation from available
inventory and consumes each sell claim once. A sell of 0.001995000 passes.
Selling 0.001995001 or lowering availability to 0.002202246 fails with
`OWNER_FLOOR`. Preflight checks the book. Health also checks the journal.

## Changes and verification

- `ops/paper/preflight.py` shares the balance parser and exact arithmetic
  context, checks available units and reconciles the net sleeve.
- `ops/paper/healthcheck.py` applies the same precision to exposures,
  affordability and remaining inventory.
- `ops/paper/rehearse_100k.py` changes only the synthetic GLD lot string
  from `1` to `1.000000000`. The holding and $75.01 loss are unchanged.
- `ops/paper/test_paper_ops.py` adds five boundary tests. This document is
  `docs/specs/FLEET-833.md`.

The synthetic fixture exercised both scripts as subprocesses with empty
environments. The post-fee case returned `{"ready":true}` and
`{"healthy":true}`. A residual mark of 10⁻²⁷ USD kept equity above $425
and caused a full $225 buy to fail with `CAP` for both market and limit
claims. The rehearsal still reported `BREAKER` at $424.99.

```text
python3 -m unittest discover -s ops/paper -p 'test_paper_ops.py' -k test_position -v
Ran 5 tests
OK

ops/paper/test_*.py discovery, Python-only selection
40 discovered, 39 run, 39 passed
```

The one excluded test, `test_capped_core_replay_to_healthcheck`, builds
the Go planner. The Python-only run leaves that compiled replay unverified.
Run `python3 scripts/diff_guard.py BASE HEAD` against the committed changes.
All fixtures are disposable. No account access, submission or activation.
