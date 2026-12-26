---
ticket: FLEET-758
title: Terminal Cobalt options corpus audit and forward drawdown episodes
base: 2e6436c9535479243e20e4a066e86bbc03397a65
scope: Tier 1 offline display
qualification: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
options_live_unlock_usd: "2500.00"
---

## Read-only contract

Set `GELT_COBALT_OPTIONS_AUDIT` before starting
`go run pkg/server/cobalt_v2_cmd.go`. Supply the absolute path to the
canonical `audit-options-corpus -out` export, including its final newline.
`pkg/server/cobalt_v2.go` reads the setting once and includes both summaries
in `GET /api/state` and the `/events` refresh fingerprint.

- `pkg/server/cobalt_v2_options_audit.go` reuses the benchmark reader
  (0600, single link, no symlinks, 64 KiB, identity rechecks). Missing,
  withdrawn or invalid input yields `options_audit.status=UNAVAILABLE`.
  The reader checks the producer schema and totals. It cannot authenticate
  operator input or independently recompute eligibility from quotes.
- `forward_episodes` summarizes each validated forward receipt from the
  same read as its book. Legacy or inconsistent histories omit the summary.
  An empty history reports zero. Raw episodes stay private.
- `pkg/server/cobalt.html` and `pkg/server/web/cobalt/terminal.{js,css}`
  show indicative spread drag in bps, stale quotes, eligible pairs capped
  at $250, contract terms and worst drawdown in percentage points. The
  server converts exact ratios to two-place WireDecimal strings once.

## Verification

`pkg/server/cobalt_v2_options_audit_test.go` uses synthetic private files
from the offline producers to exercise the HTTP projection, missing and
zero metrics, rejection and withdrawal. Record race tests, diff guard
and populated/unavailable Playwright captures at 1366×768 and 390×844
on the draft PR. Owner pixel approval is required before leaving draft.
