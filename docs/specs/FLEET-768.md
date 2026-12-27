---
ticket: FLEET-768
title: Record collector completion times for the offline options audit
base: 253309a3c2ce09232e04eb65a77dcec2d7a36115
scope: Tier 1 offline fixtures and uninstalled templates
qualification: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
---

## Collection and audit

In `cmd/gelt-shadow-fleet/`, `options.go` and `options_replay.go` reserve
the explicit `collect-options -observed-at-file` combination in the
options dispatcher. Collection without the flag keeps the legacy paths.
The strict parser accepts the watch list and samples the completion clock
after all pages and any watch batch. A UTC date rollover or a future quote
fails before publication. Earlier quotes retain their timestamps and
remain subject to the existing quality checks.

The collector locks the snapshot and sidecar directories. It verifies
the entire prior digest-to-clock mapping before acquisition and before
publication. Each private 0600 snapshot precedes the atomic clock rename
in a separate 0700 directory. The sidecar is sorted by filename and uses
one `<sha256>.json=<RFC3339Nano UTC>` row with LF per digest. Retries
retain the original clock. The 32 KiB limit fits 256 full-precision rows
(25,856 bytes). The corpus still permits 8 MiB per file and 128 MiB total.
A crash between the two publications requires recovery from trusted
evidence. An unmatched digest blocks further clocked collection and audit.
A rejected corpus cannot replace a previous report.

## Operations

Under `ops/fleet/systemd/`, `gelt-options-snapshot.service` writes
`options-audit/observed-at.txt`. The network-isolated
`gelt-options-audit.service` consumes it and `gelt-options-audit.timer`
requests 21:15 UTC on weekdays without catch-up. `gelt-shadow-cobalt.service`
pins eight inputs including the Train+Val leaderboard and audit report.

In `ops/fleet/`, `healthcheck.py` loads the reviewed sibling
`options_audit_health.py` even under isolated Python. The companion pins
the changed templates and checks optional private file metadata without
opening the report or clocks. See [the runbook](../runbooks/autonomous-fleet-ops.md#offline-options-audit)
for recovery and the limits of this evidence.

## Synthetic verification

- `options_test.go` and `options_replay_test.go` exercise pagination,
  two same-day captures through the compiled audit, stale quotes, retries,
  invalid paths, incomplete and corrupt mappings, preservation of prior
  output and a 256-capture corpus. No broker calls or real credentials.
- `test_options_audit_healthcheck.py`, `test_barbell_healthcheck.py`,
  `test_healthcheck_edges.py` and `test_fleet_ops.sh` cover isolated Python,
  exact unit arguments, metadata, cleared Cobalt environment and the
  offline audit command in a disposable home.
- Record Linux gate results and the independent review receipt on the
  draft PR. No installation, activation, orders, holdout access or spend.
