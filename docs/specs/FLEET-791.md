---
ticket: FLEET-791
issue: 593
base: 16b95f97d116c71b320c6a7e9bd0e2cd2a514ae1
scope: offline shadow templates and options inventory
tier3_locked: true
activation: false
---

# Daily catch-up and pre-sidecar options quarantine

## Timer semantics

The four post-close timers keep their existing UTC schedules and service
targets. On activation after downtime, each persistent timer can trigger
its service once if at least one calendar event was missed. The service
still uses its normal clock and input checks. This does not reconstruct
missed dates, backfill data or guarantee successful publication.

| Template under `ops/fleet/systemd/` | UTC schedule | Persistent |
|---|---|---|
| `gelt-shadow-barbell.timer` | Daily 00:15 | true |
| `gelt-barbell-lifecycle.timer` | Daily 00:25 | true |
| `gelt-options-audit.timer` | Weekdays 21:15 | true |
| `gelt-shadow-etf.timer` | Weekdays 22:05 | true |
| `gelt-options-snapshot.timer` (unchanged) | Weekdays 15:00 and 19:45 | false |

Only the corresponding four timer SHA-256 literals change in
`ops/fleet/healthcheck.py` and `ops/fleet/options_audit_health.py`.
Exact directory membership, full unit byte checks and service restrictions
remain in force. No host installation, activation or restart is included.

## Inventory and quarantine

Run `ops/fleet/quarantine_options.py` from the checkout root on Linux.
Supply explicit absolute paths. The examples use an operator-prepared
private **synthetic** fixture with separate inventory and audit directories.
The CLI has no implicit home directory, scheduler, or network dependency.

```sh
root=/absolute/path/to/private-fixture
python3 -IS ops/fleet/quarantine_options.py \
  --dir "$root/options-snapshots" \
  --observed-at-file "$root/options-audit/observed-at.txt"
```

The default and explicit `--dry-run` both print a read-only JSON inventory.
Check the sorted filename lists before any separately authorized move.

- `matched` lists verified captures with a valid observation.
- `missing_sidecar` lists verified captures absent from the mapping. The
  tool cannot distinguish old captures from an interrupted publication.
- `invalid_json` includes malformed names, digest mismatches, malformed
  JSON objects, duplicate keys and inconsistent UTC dates. Captures must
  match the collector's compact encoding with `utc_date`, `feed` set to
  `indicative` and 2 to 15,064 sorted, distinct option quotes. Quoted
  times cannot exceed a known observation. Without an observation, the
  tool can still reject quotes dated after the capture day. Structural
  checks do not establish quote quality or replace the options audit.

Exit 0 indicates a completed inventory or apply. A dry run with invalid
captures returns 1. Invalid arguments, unsafe paths, malformed sidecars,
lock conflicts and refused operations return 2. An absent or empty
mapping is an error. Each row must be a lowercase SHA-256 filename, an
equals sign and the canonical UTC RFC3339Nano timestamp ending in Z.
Use the original collector representation with up to nine fractional
digits and no trailing fractional zeros. Duplicate names, duplicate
instants, unknown filenames and blank records invalidate the mapping.
The tool never supplies a missing instant or writes the mapping.

For a synthetic apply drill, use a dedicated destination on the inventory
filesystem. Only its last directory component may be absent.

```sh
python3 -IS ops/fleet/quarantine_options.py \
  --dir "$root/options-snapshots" \
  --observed-at-file "$root/options-audit/observed-at.txt" \
  --apply --dest "$root/quarantine"
```

The three directories must be separate, non-nested, owned by the caller
and mode 0700. Input files must be owned, single-link regular files with
mode 0600. The inventory allows at most 256 captures, 8 MiB each and
128 MiB total. The mapping allows 256 rows and 32 KiB. Path components
reject symlinks and traversal. The tool acquires nonblocking directory
locks in collector order. A concurrent collector or audit can prevent
the operation. Wait for it to finish and repeat the dry run.

Apply validates the whole inventory before moving any file. It moves
only missing captures using Linux `renameat2(RENAME_NOREPLACE)` and
publishes `quarantine-receipt.json` at 0600 in the destination. This
receipt lists `moved`, `kept`, a filename-to-`sha256` mapping and reason
`missing_observed_at_sidecar`. Existing targets and receipts are never
overwritten. Compare the receipt against the dry run and verify the
remaining inventory before resuming normal operations.

Each rename is atomic. The batch spans multiple renames. On a detected
failure before receipt publication the tool attempts rollback without
overwriting either side. After interruption, a rollback conflict or a
sync error, reconcile both directories and any receipt by digest before
retrying. Preserve any staged evidence. Never manufacture clock rows.

## Offline verification

`ops/fleet/test_quarantine_options.py` exercises the CLI in disposable
roots. `ops/fleet/test_fleet_ops.sh` runs those tests and checks the four
daily schedules, both intraday windows and the unchanged template guards.

All 20 quarantine tests passed, including canonical nanosecond boundaries,
duplicate rows, unsafe paths, lock contention, late collisions and rollback.
The private template check rejected all five inverted persistence settings
and an extra directory entry. Byte comparison against the base confirmed
only four timer switches and their four SHA-256 substitutions.

The approved extension changes only the positive persistence expectations
in `ops/fleet/test_barbell_healthcheck.py` (barbell and lifecycle) and
`ops/fleet/test_options_audit_healthcheck.py` (audit). All negative
assertions remain intact. Discovery passed all 88 tests. The shell suite
passed including its 20 quarantine tests, 24 barbell tests, compiled
offline audit and temporary-root drills. No operational files were used.

From the checkout root with a private disposable HOME and TMPDIR for
Python discovery, run the following offline checks. The shell runner
builds its two fixture binaries from the local Go cache before switching
to its own disposable home.

```sh
python3 -BS -m unittest discover -s ops/fleet -p 'test_*.py'
bash -n ops/fleet/test_fleet_ops.sh
flock /tmp/zack-gelt-heavy-tests.lock env GOMAXPROCS=2 GOFLAGS=-buildvcs=false \
  GOTMPDIR="$HOME/.cache/gotmp" GOPROXY=off GOWORK=off bash ops/fleet/test_fleet_ops.sh
```
