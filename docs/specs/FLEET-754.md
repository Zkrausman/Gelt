---
ticket: FLEET-754
title: Terminal Cobalt Train+Val manifest leaderboard
base: 8e7e6b8770c484faa3050323984da3ee3289b966
scope: Tier 1 offline display
qualification: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
owner_btc_floor: "0.000207247"
---

## Startup and scope

Set `GELT_COBALT_LEADERBOARD` to an absolute, clean path to a private
`gelt.barbell.comparison.v1` file before starting
`go run pkg/server/cobalt_v2_cmd.go`. The read-only console publishes
`leaderboard` on `GET /api/state` and refreshes via `/events`.
The source is operator supplied. Schema and score checks do not authenticate
the publication or confer qualification.

## Files and invariants

- `pkg/server/cobalt_v2.go` captures the path once. Each read in
  `pkg/server/cobalt_v2_leaderboard.go` checks a single-link, owner-only
  regular file (0600, at most 256 KiB), rejects symlinks and rechecks
  identity. Missing, withdrawn or invalid input yields `UNAVAILABLE`
  with all locks intact and no rows.
- `pkg/server/cobalt.html` and `pkg/server/web/cobalt/terminal.{js,css}`
  show the supplied seven or nine manifests in Coinbase rank order.
  Both venues retain their exact 2× ranks across fee selections. The
  server rounds percentage points once to two decimals and preserves
  integer breaker dates as counts. A scored FAIL stays visible.
- `pkg/server/cobalt_v2_leaderboard_test.go` exercises the console with
  synthetic private files, separate venue ranks, long fractions, close
  scores, zeroes, malformed publications and withdrawal.

## Verification

Focused Go tests and server lint passed. Record the race suites, diff
guard and exact-head Playwright evidence on the draft PR. Inspect populated
and unavailable states at 1366×768 and 390×844. Owner pixel approval
is required before leaving draft. No broker, paid data or Holdout access.
