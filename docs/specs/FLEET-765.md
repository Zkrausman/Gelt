---
ticket: FLEET-765
title: Terminal Cobalt Batch 30 leaderboard compatibility
scope: Tier 1 read-only Train+Val display
qualification: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
owner_btc_floor: "0.000207247"
---

## Changes

- `pkg/server/cobalt_v2_leaderboard.go` accepts only complete 7, 9, 11 or
  15-tuple sets. Both venues must report 25/25 bp base crypto fees for
  `invvol` and `fixed_25bp`, or 15/25 bp for `fixed` and `spyscale`.
  The startup-only private file checks, exact 2× ranks, decimal formatting
  and unavailable response with all locks remain unchanged.
- `pkg/server/web/cobalt/terminal.js` labels each candidate with the validated
  allocator and base fees. Stress selection changes the displayed runs only.
- `pkg/server/cobalt_v2_leaderboard_test.go` exercises `GET /api/state`
  with the real 15-row publication, a 14-row truncation, individual venue
  fee mismatches, historical sets and a mixed 11-row set.

## Evidence and owner gate

The registry prefixes match both the compiled evaluator and published
board at `9a5269b`, `ab71fd0`, `b1cadcb` and `3b20aa1` respectively.
Run the standalone Cobalt console with a private copy of the publication
and with the startup path unset. Record the four exact-head Playwright
captures (1366×768 and 390×844 for each state), race tests and diff guard
on the draft PR. Keep the draft pending explicit owner pixel approval.
