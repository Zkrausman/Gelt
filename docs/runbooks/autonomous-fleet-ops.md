# Autonomous fleet operations

## Setup and boundaries

Use a reviewed Linux checkout with Bash, glibc with renameat2, coreutils,
diffutils and Python 3.12+ with SQLite. From the repository root run
`bash ops/fleet/test_fleet_ops.sh`. Keep inputs on local storage in private
0700 directories. Only use trusted, static, credential-free staging copies.
Never point these examples at a running service or account.

Before any activation obtain owner approval for the exact revision, strategy
inventory, paths, isolation, monitoring, Stop authority and rollback plan.
Require independent review, exact-source CI, offline replay and a successful
restore drill. Paper, paid calls and deployment need separate authorization.
Keep the $90 cutoff and $100 monthly cap. Tier 3 stays locked.

## Snapshot and recovery

Prepare a quiescent staging tree with manifests, source metadata, strategy
snapshots, ledgers, JSONL audit streams and closed, checkpointed SQLite files.
Compare it with the expected inventory first. Include only .json, .ledger,
.jsonl, .db, .sqlite or .sqlite3 files. Remove nothing from the original.
If sidecars exist, obtain a fresh consistent export. Never discard a WAL.
Use a separate existing private parent for archives. Keep writers out of both
trees throughout. Example with explicit synthetic paths relative to the checkout:

```bash
ops/fleet/backup_restore.sh --dry-run backup fixtures/staged archives/run-01
ops/fleet/backup_restore.sh backup fixtures/staged archives/run-01
ops/fleet/backup_restore.sh verify archives/run-01
ops/fleet/backup_restore.sh drill archives/run-01
```

A dry run validates inputs without publication or restore. Backup verifies a
temporary sibling before atomic publication. Verification recomputes the full
file list and SHA256SUMS relative to data/ and checks SQLite integrity.
Checksums detect corruption. Authenticate provenance separately. Drill copies
to a fresh private directory in /tmp, verifies again and removes it on exit.
On failure quarantine the copy and try a known-good generation.

For recovery after owner approval, verify and drill first. Copy only the
verified data/ tree into **new empty offline staging**. Check SHA256SUMS from
there with `sha256sum -c` against the archive index. Replay the authoritative
ledgers with matching source and configuration hashes, compare balances,
audit continuity and expected strategy IDs. Retain the previous generation
and require owner sign-off before any cutover. There is no in-place restore.

## Upgrade, rollback and strategy changes

Record the revision, manifest hashes and last complete bar. Snapshot before
upgrading. Replay the candidate in separate state against the same pinned tape
and compare results. On mismatch hold activation and rehearse recovery with
the previous binary and matching snapshot. Preserve newer evidence for
reconciliation. Never overwrite or rewind an active journal.

Copy a reviewed JSON example from cmd/gelt-shadow-fleet/manifests into a
separate manifests directory. Use version 1, a new unique lowercase strategy_id,
positive decimal starting_cash, explicit fee_bps and slippage_bps and one or
two supported daily rules with distinct symbols. Replay using
`gelt-shadow-fleet -mode replay -manifests DIR -state NEW_DIR -tape FILE -sha256 DIGEST`.
Confirm enrollment and no quarantines before proposing the change.

## Probe and alerts

```bash
python3 -IS ops/fleet/healthcheck.py --export fixtures/fleet.forward.json --pid-file fixtures/daemon.pid --min-free-bytes 1073741824
```

Exit 0 means all checks passed, 1 means unhealthy or unavailable input,
2 means CLI misuse. Use the forward v1 export and a trusted decimal PID file.
Require yesterday's UTC bar in every current book. The probe checks reported
books only, exact rational conservation, free bytes on the export filesystem
(default 1 GiB) and Linux process state. A reused PID can pass. Independently
confirm daemon identity, expected inventory and feed provenance.

For stale bars, disk pressure, missing process, demotion or circuit breaker,
hold new grants, preserve logs and escalate to the owner. Check the last good
bar, space, book identities and conservation before considering recovery.
Never auto-promote or reset a breaker. Stop and expiry leave GTC orders and
uncertain holds outstanding. Require reconciliation of original identity,
terminal status, fills, fees and account before release. Preserve the
0.000207247 BTC owner floor.

## User service reference only

These two one-shot examples assume an offline checkout and fixtures beneath
the user's home. Keep them as documentation. No installation or activation
is part of this procedure. Require user namespace and syscall filtering support
and verify sandbox enforcement before considering use.

```ini
[Unit]
Description=Offline fleet export check

[Service]
Type=oneshot
WorkingDirectory=%h/Gelt
ExecStart=/usr/bin/python3 -IS ops/fleet/healthcheck.py --export fixtures/fleet.forward.json --pid-file fixtures/daemon.pid
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=read-only
PrivateTmp=yes
PrivateDevices=yes
RestrictAddressFamilies=AF_UNIX
SystemCallFilter=~@network-io
CapabilityBoundingSet=
UMask=0077
```

```ini
[Unit]
Description=Offline fleet recovery drill

[Service]
Type=oneshot
WorkingDirectory=%h/Gelt
ExecStart=/usr/bin/bash ops/fleet/backup_restore.sh drill archives/run-01
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=read-only
PrivateTmp=yes
PrivateDevices=yes
RestrictAddressFamilies=AF_UNIX
SystemCallFilter=~@network-io
CapabilityBoundingSet=
UMask=0077
```
