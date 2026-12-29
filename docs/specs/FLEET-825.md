---
ticket: FLEET-825
issue: 659
scope: Offline capped-core demotion and recovery in synthetic route previews
tier3_locked: true
files:
  - internal/router/router.go
  - internal/router/capped_core_demote.go
  - internal/router/capped_core_demote_test.go
  - internal/lifecycle/run.go
  - internal/lifecycle/reentry_hysteresis.go
  - internal/lifecycle/reentry_hysteresis_test.go
  - test/shadow_e2e/capped_core_demote_reentry_test.go
  - docs/specs/FLEET-825.md
---

# Capped-core demotion and recovery

The existing `gelt-lifecycle -route-plan` replay path applies the gate to
`lowvol-capped-core`, `barbell500-lowvol-capped-core-fixed` and
`barbell500-lowvol-capped-core-invvol`. The synthetic inventory binds each
sleeve to the lifecycle digest. A capped-core sleeve can own multiple assets.
Single-leg capital tapes and options previews cannot represent this book.

## Decision contract

- On the triggering bar, `FLATTEN_TO_ZERO` halts entries and removes only
  the sleeve's units. Native slow loss CUSUM (`ALPHA_DECAY`) reports
  `CUSUM`. Either fast direction, a policy drawdown breach, or daily or
  rolling realized minus modeled slippage above 10 bps also trips. Existing
  stricter safety exits still apply. Comparisons use exact `money.Decimal`.
- Every plan retains `tier3_locked: true` and reserves 0.000207247 BTC
  before validating all claims. Residual funded positions after an exit
  must flatten even after a later generic promotion or a restart.
- N comes from the journal-bound v2 `cooldown_bars` policy. Zero disables
  recovery. The gate reconstructs the streak from all committed receipts
  and the fresh observation. A preview writes nothing. Commit observations
  with the existing lifecycle command. Duplicate previews earn no credit.
- Each qualifying UTC day needs complete daily and decay measurements,
  zero detector trips, drift at most 10 bps, no watch, current data and
  a healthy lifecycle decision. A new breach resets credit. Missing days
  break continuity. Native checkpoint resets cap the observed count.
- A clean initial qualification or completed recovery yields at most
  `PAPER_ELIGIBLE`. This remains shadow-only with zero weight and entries
  halted. The generic lifecycle journal retains its stage vocabulary.
  No orders, account access, activation, data ingestion or live authority.

## Verification

The compiled sequence starts a fresh process for every observation. It
uses invented GLD and BTC positions, a generic 15 bps threshold and N = 2.
The three-second deadline starts after compilation and includes the
private fixtures, previews, duplicate preview and journal commits.

| Bar | Trigger or evidence | Required action |
| --- | --- | --- |
| 0 | Complete baseline | PAPER_ELIGIBLE |
| 1 | 30% drawdown | FLATTEN_TO_ZERO, both legs, exact BTC floor |
| 2 | 10 bps | COOLDOWN, one clean bar |
| 3 | 10.00000000000000000001 bps | FLATTEN_TO_ZERO, reset |
| 4 | Generic policy passes | COOLDOWN, one clean bar |
| 5 | Second consecutive clean observation | PAPER_ELIGIBLE |

Unit cases cover exact rational thresholds, all four triggers, interrupted
streaks, sibling isolation, replay beyond the display window, underfunded
inventory and locked-tier rejection.

## Local evidence

Linux amd64, Go 1.26.12, offline dependencies, GOMAXPROCS=2 and Go
parallelism 2. The following checks passed on the implementation based on
`ec5016a47dc3be926b50eae504ee57d503e0aa5c`.

| Check | Result |
| --- | --- |
| Focused lifecycle, router and compiled sequence | Passed, sequence 64.434095 ms excluding build |
| Race tests, router and lifecycle | 3.323 s and 6.220 s |
| Race tests, shadow E2E | 93.323 s, sequence 313.422227 ms excluding build |
| Race tests, archcheck | 7.300 s, no new islands |
| Vet, router, lifecycle and shadow E2E | Passed |
| golangci-lint 2.15.0, repository new findings | Zero issues |
| Python diff guard | One existing wiring island, zero new |

These are synthetic replay checks only. The three-second budget applies
to the compiled sequence, not the containing package or its build.

### Review correction

Replaying the just-committed Nth bar on `066ddbe` returned COOLDOWN
despite two clean observations and the same receipt key. The regression
failed on day three before the fix. A retry now rechecks an earned recovery
from its original stage and preserves it only on a healthy observation.
The regression compares action, count and key after both the first and
last clean bars. Focused race tests passed across lifecycle, router and
the compiled sequence (295.590717 ms). Scoped vet and lint passed.

### Committed retry breaches

A repeated observation can exceed the capped-core limit while the
generic policy still accepts it. The existing replay checkpoint now
retains the latest suppressed breach per capped-core sleeve, bound to
the original receipt sequence, key and strategy. Reconstruction applies
the exit at that receipt before counting subsequent healthy bars. The
receipt journal stays immutable. A preview cannot update the checkpoint.

The restart regression revises a healthy bar to 16 bps realized minus
5 bps modeled under a generic 15 bps limit and two-bar cooldown. It checks
duplicate commits, clean retries, cold and cached reconstruction, residual
inventory, both recovery bars and rejection of a mismatched checkpoint key.

The regression failed against the implementation from `3d1d3bd` with
an unchanged checkpoint. It passed with the fix. Race suites passed for
router, lifecycle, shadow E2E and archcheck, with zero new wiring islands.
The compiled sequence took 282.695177 ms excluding build. Scoped vet and
repository new-findings lint passed after restricting fixture reads to the
temporary directory and rerunning the router race suite.

### Unhealthy recovery retries

A suppressed unhealthy observation without a breach revokes the original
bar's recovery credit. The checkpoint stores the latest such reset per
sleeve separately from the exit, bound to the strategy, receipt sequence
and key. A subsequent clean retry cannot restore that bar's credit.
Reconstruction retains the original exit identity for residual holdings.

The stale-feed regression commits one healthy bar after the 11 bps retry
exit, recommits it stale twice, then retries it clean. Cold and cached
previews must show zero credit, one clean bar and finally PAPER_ELIGIBLE
after two fresh bars. A flat sleeve stays flat throughout.

The new regression retained one erroneous credit against `9933516` and
passed with the reset fix. Both checkpoint regressions passed under race
after integrating `880aa117`. The router, lifecycle, shadow E2E and
archcheck race suites passed, with no new islands and a 321.799089 ms
compiled sequence excluding build. Scoped vet and lint passed.
