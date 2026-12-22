---
ticket: FLEET-637
base: 563f3628cc1c981988f613a0a9a9c1d1cfe55cbb
scope: synthetic lifecycle replay and in-memory sleeve routing
tier3_locked: true
activation: false
---

# Simulated lifecycle routing

## Qualification and safety

`lifecycle.policy.v1` keeps its existing qualification, receipt and oracle
semantics. For a new synthetic history, use `lifecycle.policy.v2`. Historical
OOS days, closed trades and all other qualification checks still apply.
A shadow observation also needs current cumulative `shadow_forward_days`
and `shadow_trades` in the per-bar evidence. Defaults are 7 days and 15
trades. Neither counter may regress for promotion. Days are bounded by
the bar count and the inclusive interval since `trade_from`. The synthetic
producer supplies trade counts. Paper and cooldown bars retain the last
shadow counts. Clean cooldown bars return a demoted strategy to shadow.

Paper tenure starts at zero. Each consecutive qualified, fresh daily bar
adds a day. Stale or missing evidence resets credit even if the bar was
already committed. The checkpoint binds that reset to the prior receipt
without rewriting it. A clean retry of the same bar cannot restore credit.
The next qualifying daily bar starts at day one after restart.
At `min_paper_days` (default and minimum 90), `paper_age_met` records age
only. The owner gate remains required.
Unlocks, grants in the policy and live targets are rejected. The only
modeled live origin allowed in replay is a safety demotion. No live adapter,
broker calls, account access, order submission or activation is provided.

Drawdown, slippage drift, CUSUM decay and fast breaks can demote on the
observation that detects them, including a same-bar safety change after
promotion. There is no age grace period.

## Offline entry point

Use a synthetic replay export and matching evidence. For example, for
strategy `alpha` with an all-a rule digest, positions.json could contain

```json
{
  "inventory": {"BTC": "0.001207247"},
  "sleeves": {
    "alpha": {
      "rule_digest": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
      "units": {"BTC": "0.001"}
    }
  }
}
```

```sh
go run ./cmd/gelt-lifecycle -route-plan \
  -policy cmd/gelt-lifecycle/policy.simulated.json \
  -fleet replay.json -evidence evidence.json -positions positions.json \
  -as-of 2026-01-07T00:00:00Z
```

Without `-state`, the preview starts with empty history. Supply `-state DIR`
to evaluate the next observation against a previously committed synthetic
replay with the same tape hash and exact policy bytes. Run the ordinary
offline lifecycle command separately to commit observations. Preview
checks the receipt chain and checkpoint under a shared lock, produces
one JSON plan on stdout and leaves all files unchanged.

Use nonnegative exact base-asset units and one digest-bound sleeve per
strategy, including empty sleeves. The ledger reserves 0.000207247 BTC
before validating aggregate claims. Excess claims abort the whole plan.
A fresh, positively weighted shadow promotion permits simulated entries.
Holds, shadow observations and previously committed transitions halt
entries. A demotion halts entries and removes only that sleeve's units
from simulated inventory. Committing a lifecycle decision leaves the
ledger untouched. The router reconstructs each sleeve's last demotion
from the full verified journal, including decisions outside the snapshot's
20-receipt window. Residual units still flatten against that receipt after
a pause, cooldown, shadow re-entry or a later recorded promotion. An
empty ledger discharges the obligation without another flatten.

On a fresh re-promotion from zero, the plan returns `zero_before` with
the new promotion receipt key. Carry this field in the synthetic sleeve
when attributing new units to that allocation. It is a ledger assertion
for that specific committed paper spell. Missing or stale attribution
leaves residual units subject to flattening. It cannot authorize a fresh
promotion with holdings. A new demotion invalidates the previous key.

## Files and verification

- `internal/lifecycle/input.go`, `decision.go`, `run.go` and `lifecycle_test.go`
  cover policy, preview, checkpointing and gate tests. Tests cover both threshold sides,
  locked day 90, four immediate demotions and cooldown re-entry.
- `internal/router/router.go` and `router_test.go` implement and exercise
  the execution interface, private ledger, reserve, batch and replay checks.
- `cmd/gelt-lifecycle/main.go`, `main_test.go` and `policy.simulated.json`
  supply the CLI, deterministic fixtures and example v2 thresholds.
- `docs/specs/FLEET-637.md` records the contract and evidence.

Focused race tests for lifecycle, router, CLI and archcheck passed,
including the unchanged Pillar 2 oracle. Reachability increased from
35/44 to 36/45, with nine existing islands and no new ones. M1, M2, W
and 17 had zero findings. L retained one existing finding.
