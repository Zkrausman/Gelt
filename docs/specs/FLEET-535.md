---
ticket: FLEET-535
scope: offline lifecycle simulation
activation: false
tier3_locked: true
---

# Offline lifecycle and sleeve allocation

Only internal/lifecycle/{input,decision,allocate,run,lifecycle_test}.go,
cmd/gelt-lifecycle/{main.go,main_test.go,policy.example.json} and this
spec change. No account, order, service, database, webhook or runtime wiring.
The stage names describe simulations, including when reading a forward file.

## One evaluation

Use a private trusted Linux state directory separate from the upstream
fleet. Supply the simulation clock explicitly. Age runs from the UTC bar
start, so allow for the duration of a daily bar. For example, after the
FLEET-531 replay ending on January 1, run the following.

```sh
go run ./cmd/gelt-lifecycle -policy cmd/gelt-lifecycle/policy.example.json \
  -fleet "$FLEET/fleet.export.json" -as-of 2024-01-02T00:00:00Z -state "$OUT"
```

The example policy is a fixture. Keep every field except optional
cooldown_bars. Use a separate directory for each policy file, replay tape
or mode. Supply fleet.forward.json for offline analysis of a forward export.
Schema, Source.Mode, forward mode, each state and any evidence must agree.
Forward SHA256 is empty in the producer. Pin Source.Start and all prior
Source.Enrolled dates, matching each active trade_from. New enrollments
can extend the map. Missing or changed boundaries, including old forward
checkpoints without these pins, require a separate directory. Two forward
sources with identical producer boundaries and config are indistinguishable.
Replay retains its tape digest binding.
Use the full fleet for each tick. Regressions, missing prior IDs, conflicting
config revisions, repeated keys and ambiguous inputs fail the run.

Fleet has no stressed trade series, pairwise correlation, realized slippage
comparison or volatility. Supply trusted, independently computed per-bar
observations with optional `-evidence observations.json`. Replace the example
digest with the exact Config. The engine checks identity and bounds. It
cannot establish provenance or verify the supplied research statistics.

```json
[{
  "strategy_id": "alpha",
  "mode": "replay",
  "rule_digest": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
  "bar_ts": "2024-01-01T00:00:00Z",
  "oos_days": 90,
  "closed_trades": 12,
  "net_expectancy_bps_2x": "120",
  "max_pairwise_corr": "0.19",
  "realized_slippage_bps": "7",
  "modeled_slippage_bps": "5",
  "volatility": "0.2"
}]
```

## Decisions and arithmetic

A fleet book defaults to shadow_active. Optional initial_stage can start
earlier at proposed, compiled or qualified. Each clean distinct bar advances
one stage along that sequence to shadow_active and then paper_allocated.
Missing evidence prevents promotion. Volatility is optional for equal
weights. Correlation uses absolute magnitude. Strict breaches of drawdown
or realized minus modeled slippage demote immediately, even if stale or
other evidence is absent. Complete failing qualification also demotes.
Gap, halt, missing freshness, future or old bars and forward expected-bar
mismatches freeze promotion with PROMOTION_FROZEN_STALE_FEED.

A positive cooldown_bars requires that many successive clean observations
after demotion before shadow reentry. Zero or absent disables reentry.
A subsequent halted observation pauses a demoted book. Optional target_stage
can only request the next safety step from paper_allocated through demoted,
paused and retired. The final stage is absorbing. A false Tier 3 lock or
live_allocated raises TIER3_LOCKED_OWNER_GATE.

The State decoder reads big.Rat strings. Decimal journal metrics use exact
strings, including reduced recurring fractions. No finite decimal can
represent 50/3. Receipt.DisplayMetric alone projects it to 16.66666667 for
display. Decisions and receipt JSON retain 50/3. The snapshot uses native
money.Decimal JSON for finite weights and cash. Size paper sleeves in
whole 0.00000001 units below both the proportional entitlement and the cap.
All unassigned units stay in cash. Inverse volatility and diagonal-covariance
risk parity coincide. No covariance matrix is supplied. Positive volatility
sleeves share proportionally to reciprocal volatility, zeroes receive zero
unless all measured volatilities are zero, when equal weights apply. Missing
volatility excludes the sleeve in those modes. Empty eligibility is all cash.

## Restart and evidence

Under a directory lock, receipts.jsonl records transitions and holds in
sequence. The SHA-256 key concatenates strategy ID, UTC RFC3339 whole-second
bar, destination and hex Config. The numeric bar_unix metric reconstructs
that key independently of the evaluation clock. Repeated bars cannot climb
the ladder or advance cooldown. A later safety demotion or pause can still
commit. binding.json pins the source and policy bytes and checksums the
committed prefix. It also records same-bar cooldown revocations by receipt
key so a stale or failing re-evaluation clears the streak without duplicating
an immutable receipt. A complete synced suffix can be recovered. A torn line
or damaged prefix stops processing. Keep the journal and binding together.
snapshot.json is replaceable and includes up to 20 recent receipts.
Local Router alerts in alerts.jsonl are best effort after journal sync.
The checkpoint tracks feed health independently of receipt keys. A stalled
bar entering a gap emits one FeedGap until recovery, even across restarts.
An interruption can lose an alert. No remote destination is configured.

Focused standard and race tests cover exact limits, simultaneous stale freeze
and demotion, cooldown reset, isolation, Tier 3 refusal, corrupted journals,
allocation and restart. The replay CLI smoke using two synthetic one-day
bars produced five shadow holds then zero new receipts and cash 1. The
forward-gap fixture is mocked. No live feed or operational readiness claim.
