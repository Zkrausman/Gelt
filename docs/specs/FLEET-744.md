---
ticket: FLEET-744
title: Cobalt and daily digest for the two $500 shadow books
base: 6b73c8570c6ff4c72995fa3034897f8ffbd7ae60
scope: Offline templates and synthetic forward receipts
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
activation: false
holdout_accessed: false
---

## Read-only projections

`ops/fleet/systemd/gelt-shadow-cobalt.service` supplies both private
`barbell-forward/` paths through the cleared environment. The install
target is `default.target` for a separately enabled user service. The
loopback bind, sandbox and credential isolation remain intact.

`ops/fleet/healthcheck.py` pins the unit and checks all six assignments
and the install stanza. The paired v1 reader accepts the original anchored
format and #551's final `drawdown_episodes` array up to the producer's
512 KiB receipt limit. It checks canonical exact values, daily intervals,
recovery, depth and rounded maximum drawdown. Both tape hashes, coverage
and cutoff must still agree.

`cmd/gelt-shadow-fleet/daily_digest.go` reads the scheduled directory.
It supports direct exports only if that directory is absent. JSON and
Markdown show each book independently, with `UNAVAILABLE` for missing,
unsafe, malformed or future input. Net dollars and return use published
equity less the $500 starting value. Owner BTC stays separate. Breaker
state reports the latch and makes no claim about completed exits.

## Synthetic verification

- `ops/fleet/test_healthcheck_edges.py` and `ops/fleet/test_fleet_ops.sh`
  extend the existing startup assertions to six assignments.
- `ops/fleet/test_barbell_healthcheck.py` checks re-pinned mutations and
  exact episode arithmetic. The shell drill builds the CLI, publishes both
  synthetic books, reads the digest and corrupts each receipt in isolation.
- `cmd/gelt-shadow-fleet/daily_digest_test.go` covers missing and private
  inputs, warmup, active and halted books, both formats and shadow locks.

No host service changes, collector runs, credentials, orders or paid calls.
