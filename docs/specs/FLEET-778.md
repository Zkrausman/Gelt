---
ticket: FLEET-778
base: af16deda3633b39a3cda06e114f64185892d6d96
scope: Tier 1 offline ETF research and synthetic options comparison
qualification: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
options_live_unlock_usd: "2500.00"
---

# Batch 34 delivery

## Scope and changed files

- `internal/barbell500/etf_meanrev.go` and `internal/barbell500/etf_meanrev_test.go`
  implement and exercise ReplayETFMeanReversion. The opt-in test connects
  the pinned macro reader to the complete Go replay and saved results.
  This standalone two-window ETF experiment adds no combined manifest
  variant or new operator.
- `internal/options/iv_selector.go` and `internal/options/iv_selector_test.go`
  implement CompareWithSelector and check exact synthetic evidence.
- `cmd/gelt-shadow-fleet/options_compare.go` and
  `cmd/gelt-shadow-fleet/options_compare_test.go` wire the opt-in switch,
  unchanged comparison defaults and canonical private export.
- `docs/research/batch34-orthogonal-meanrev-and-options.json` and
  [the report](../research/batch34-orthogonal-meanrev-and-options.md)
  record the two historical ETF windows, rules, costs, correlation,
  breaches and separate synthetic options results.
- `docs/specs/FLEET-778.md` records boundaries and reproduction.

## Operator contract

Append the bare switch `-select-vertical` to
`-op compare-options-strategies` with a complete `-contract-terms-file`.
Default invocations retain the original schema, controls and budgets.
The additional `vertical_selector` object contains one decision for
each 1×, 2× and 3× fee tier. It is independent of the rolling controls.
Only standard unadjusted 100-share contracts with multiplier 100 qualify.
Both original continuity checks apply. Require 14–45 DTE at entry,
strictly greater than close_dte, and close_dte at least two.
Reject any missing exit evidence. A valid empty selection is NONE.

Reserve four leg fees plus the debit or full credit strike width times
100. No premium finances collateral. Never exceed $75 or available
cash. No Paper or live access, holdout access, market fetch, activation,
spending, deployment or change to OwnerBTCFloor.

## Verification

From the checkout root with Go 1.26.12 and the shared heavy-test lock,
use the following focused checks. The environment switch enables only
the pinned macro path. Normal tests verify the saved report and fixtures
without a local data dependency.

```sh
export GOFLAGS=-buildvcs=false GOTMPDIR="$HOME/.cache/gotmp"
GELT_BATCH34_TRAINVAL=1 go test -p 2 -count=1 -run '^TestBatch34PinnedETF$' ./internal/barbell500
go test -p 2 -exec 'env -u GOTMPDIR' -run 'Test(Dip|VerticalSelector|CompareVerticalSelector|CompareOptions)' ./internal/barbell500 ./internal/options ./cmd/gelt-shadow-fleet
```

The historical replay matched all six stored ETF rows exactly. At 2×,
pullback net return was 1.110553% in 2022 and 4.866039% in Train+Val.
Synthetic tests check 150 bp equality and excess, $75 funding, gross
credit rejection, forced closes and absent evidence. Record final
Linux checks, architecture baseline and independent review on the draft.
