---
ticket: FLEET-542
scope: offline fleet operations
activation: false
---

# Offline snapshot and health drill

- `ops/fleet/backup_restore.sh [--dry-run] backup SOURCE NEW_ARCHIVE`
  publishes a checksummed directory from a private, quiescent staging tree.
  `verify ARCHIVE` checks inventory, hashes and SQLite integrity.
  `drill ARCHIVE` additionally copies and rechecks in disposable storage.
  Links, special files, sidecars and existing targets fail closed.
- `ops/fleet/healthcheck.py --export FILE --pid-file FILE` reports forward
  bar freshness, exact book conservation, disk and PID status in JSON.
  Exit 0 healthy, 1 unhealthy, 2 usage error.
- `ops/fleet/test_fleet_ops.sh` builds disposable synthetic inputs.
- [Operator runbook](../runbooks/autonomous-fleet-ops.md) covers recovery,
  alerts, owner gates and reference-only user service examples.

## Observed offline evidence

Bash syntax checks, Python byte compilation and the fixture suite passed.
The drill preserved source bytes. The suite rejected changed content,
altered checksums, a directory link, invalid SQLite, a WAL sidecar and
destination reuse. It detected stale bars, broken conservation, low space,
an absent PID and empty books. No service, provider, deployment, live
restore or activation was tested or authorized.
