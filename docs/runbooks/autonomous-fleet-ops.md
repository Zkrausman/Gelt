# Autonomous fleet operations

## Setup and boundaries

Use a reviewed Linux checkout with Bash, glibc with renameat2, coreutils,
diffutils, Python 3.12+ with SQLite and the cached Go toolchain and modules. From the repository root run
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
PrivateTmp=yes
RestrictAddressFamilies=AF_UNIX
SystemCallFilter=~@network-io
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
PrivateTmp=yes
RestrictAddressFamilies=AF_UNIX
SystemCallFilter=~@network-io
UMask=0077
```

## Daily public shadow clock (FLEET-546 and FLEET-661)

These are source templates for a dedicated, credential-free Linux user.
The morning review uses disposable inputs. The offline replay examples
require a separate, private workspace. Installation, activation and
operational checks are for Zack after separate authorization. Never apply them to an existing
trading user, service directory or account. Do not enable lingering, change
permissions on system directories or substitute an existing fleet database.

### Morning review

From the reviewed root, run this single Bash command. The tests build the
local binary offline and run the finite daily spine twice with invented
six-symbol frames under a disposable home. When available,
`systemd-analyze --root=... --man=no --generators=no verify`
checks syntax with placeholder targets and an inert executable in an isolated
root. It cannot establish user namespace support or installed configuration.

```bash
python3 -B -m unittest ops.fleet.test_barbell_healthcheck ops.fleet.test_healthcheck_edges ops.fleet.test_options_audit_healthcheck -v && flock /tmp/zack-gelt-heavy-tests.lock bash ops/fleet/test_fleet_ops.sh
```

The shell check also exercises the two offline commands below with synthetic
inputs. It verifies the cleared environment using an inert substitute.
It never launches Cobalt, starts a timer or requests a market-data update.

### Cobalt inputs and clock evidence

Review the complete unit templates against the SHA-256 pins in
`ops/fleet/healthcheck.py` and its required sibling `options_audit_health.py`.
Keep the two reviewed files together, including for isolated Python invocations.
Cobalt clears inherited variables with `/usr/bin/env -i` and accepts these
eight startup assignments.

```text
GELT_COBALT_ETF_FORWARD=%h/.local/state/gelt-shadow/etf-forward/etf.forward.json
GELT_COBALT_OPTIONS_DIR=%h/.local/state/gelt-shadow/options-snapshots
GELT_COBALT_ETF_LOWVOL=%h/.local/state/gelt-shadow/etf-forward/etf.lowvol.forward.json
GELT_COBALT_BENCH_SUMMARY=%h/.local/state/gelt-shadow/bench/cobalt.bench.json
GELT_COBALT_BARBELL_FORWARD=%h/.local/state/gelt-shadow/barbell-forward/barbell.forward.json
GELT_COBALT_BARBELL_INVVOL=%h/.local/state/gelt-shadow/barbell-forward/barbell.invvol.forward.json
GELT_COBALT_LEADERBOARD=%h/.local/state/gelt-shadow/bench/barbell500-unified-trainval-leaderboard.json
GELT_COBALT_OPTIONS_AUDIT=%h/.local/state/gelt-shadow/options-audit/options.audit.json
```

Systemd expands `%h`. The console reads only the selected sources and stays
on `127.0.0.1:8090`. A template edit does not change the running process.
Any deployment or service start needs separate approval.

Use these read-only checks only for an authorized, quiescent staging
tree, as the intended user with the matching absolute home. The first
checks all fourteen templates, including the exact Cobalt command and
`WantedBy=default.target`. It permits absent publications
before the collector creates them. It rejects symlink components, unsafe
ETF report types or links, and an existing options directory unless it is
owned by the user and exactly 0700. It never enumerates that inventory.

```bash
python3 -IS ops/fleet/healthcheck.py --templates ops/fleet/systemd
python3 -IS ops/fleet/healthcheck.py --all-clocks "$HOME/.local/state/gelt-shadow"
```

The second command also checks the crypto generation, ETF ledger and
environment file permissions (metadata only). It requires a nonempty
`options-snapshots` directory under the supplied absolute root within the
user's home. Exit 1 means insufficient evidence. Check the individual
booleans and `etf_status`. Neither probe queries a running unit.

Keep three kinds of evidence separate.

1. **Timer tick.** The options timer requests 15:00 and 19:45 UTC on
   weekdays. It does not consult exchange holidays or confirm publication.
   On December 24, 2026, 15:00 UTC could be in session, while 19:45 UTC
   falls after the 18:00 UTC early close. December 25 is closed even
   if a weekday tick fires.
2. **Inventory.** The options health flag checks directory metadata,
   bounded files, SHA-256 names and the indicative feed. Cobalt also
   requires private 0600 files and validates capture structure. Its
   `current` means the latest UTC date equals today. Counts and roots
   combine captures on that date. Neither result proves a specific tick,
   an eligible session or a usable quote. Indicative data is not OPRA.
3. **Usable legs.** Require independent, trusted capture times and an
   eligible session. Each leg needs its own quote timestamp no later than
   the observation and at most 15 minutes old. A recent trade, timer,
   filter, file time or dashboard date cannot supply that evidence.
   Missing or stale legs mean hold. Never infer fills.

### Offline options audit

The review-only `gelt-options-audit.timer` requests a weekday check at
21:15 UTC with no missed-run catch-up. The matching network-isolated
oneshot runs `audit-options-corpus` against local `options-snapshots/`
and writes only `options-audit/options.audit.json` under the shadow root.
It clears the environment and discards the duplicate report on stdout.
The leaderboard remains a separate, operator-supplied Train+Val file.
Cobalt validates its contents. The template check pins its path only.

The snapshot and audit templates share a private 0700 directory,
`options-audit/`. Both pass `-observed-at-file` with the absolute path to
`observed-at.txt` there. The collector takes the UTC time after the final
page and any watched contracts arrive. It keeps every quote timestamp.
Two distinct intraday observations can share a UTC date. Pagination gives
no evidence of simultaneous fills. Repeating the same digest keeps the
first timestamp, even at the 256-capture limit.

Start with an empty snapshot directory and no sidecar, or a complete
matching set with trusted acquisition evidence. The collector publishes
the snapshot first, then atomically replaces the sorted clock file.
An interruption between those steps leaves an unmatched digest. Collection
with the sidecar and the scheduled audit both refuse incomplete mappings.
Preserve the files and the last report. Restore a verified matching set or
start a separate empty corpus. Never backfill from a quote, file time or
schedule. A prior report can survive a failed run. Contract eligibility
requires separate verified terms. All results remain shadow-only.

Both probes check only metadata for these two optional publications.
`--all-clocks` omits `checks.options_observed_at` and `checks.options_audit`
independently when absent. Require an owner-only 0700 directory and
nonempty, owned, single-link 0600 regular files without symlinks. The
limits are 32 KiB for the clocks and 64 KiB for the report. A green
metadata check says nothing about content, freshness or timer success.
Use the audit exit status and review the report before relying on it.

### Before Monday’s options audit

For a separately authorized operator only. Finish before Monday’s first
15:00 UTC collection. Waiting for the 21:15 audit can already block the
collector. These instructions grant no permission to change the host.

1. Confirm all writers are quiescent. Verify the private shadow root,
   ownership and link-free paths. Inventory the SHA-256 snapshot names
   against the exact keys in `options-audit/observed-at.txt`. Preserve a
   private manifest of original names, hashes and any unmatched keys.
   Stop on unsafe paths, unexpected files or an uncertain writer.
2. If the corpus predates the sidecar, or any mapping is missing or
   ambiguous, quarantine the **whole generation**. Under a new owner-only
   0700 directory outside the active tree on the same filesystem, preserve
   `options-snapshots/`, any original sidecar and the previous audit report
   together. Use no-clobber renames, retain 0600 files and verify the
   inventory against the manifest. Record absent files as absent.
   On interruption keep writers paused and reconcile both locations.
3. Start a separate empty 0700 `options-snapshots/` with a private 0700
   `options-audit/` and no sidecar or old report in the active set. Only an
   authorized collector can populate it with actual acquisition times.
   Never synthesize timestamps from a quote, mtime, filename, timer,
   quarantine time or another capture. Do not merge legacy files back.
4. Before accepting Monday’s audit, require a nonempty corpus, one trusted
   observation per digest, no extra keys, a successful audit exit and a
   matching new report. On any gap, hold and preserve the evidence.
   Restore only a complete, verified generation while writers are idle.

### Combined $500 forward shadow clock

The forward service and timer are offline review material. They grant no
installation, activation, credentials or order authority. The oneshot needs
the reviewed `healthcheck.py` and `options_audit_health.py` beside the
reviewed binary under `%h/.local/state/gelt-shadow`. Its application
environment is empty and its network is private. Only `barbell-forward/`
is declared writable under the shadow root.

The nonpersistent timer requests 00:15 UTC daily. The weekday ETF clock
requests 22:05 UTC and the daily crypto clock requests 00:05 UTC. Ordering
does not start either collector. The service reads the private
`etf-forward/etf.forward.json` pointer and selects
`etf-snapshots/<tape_sha256>.json` by digest. Keep the snapshot and the
entire `tape/bars.json` history. Never choose by filename order or mtime.

1. The read-only `--barbell-inputs` check requires the final crypto bucket
   to end at today's UTC midnight and the ETF pointer to predate it.
   An ETF-only refresh waits for the next crypto day. A changed snapshot
   at the same cutoff cannot replace a receipt.
2. The existing simulator verifies the snapshot bytes, required exchange
   sessions and prior history for each mode. A holiday carries the prior
   close. A missing open session fails. Fixed writes `barbell.forward.json`
   and bounded InvVol writes `barbell.invvol.forward.json`. Each replacement
   is atomic. An interrupted pair may need a retry with identical inputs.
3. The read-only `--barbell-published` check requires both receipts to match
   the selected tape hashes. A repeated successful check at the same cutoff
   proves no new day. After the next ETF refresh, use `--all-clocks` to
   inspect the last completed pair independently of the newer pointer.

In `--all-clocks`, `barbell_status` is `unavailable` before either receipt
exists. This omits the optional check and supplies no readiness evidence.
A partial pair, changed file, wrong owner or mode, symlink, inconsistent
accounting or legacy receipt without history anchors is `invalid`. A prior
UTC cutoff is `stale` immediately after midnight, including the interval
before the daily tick. Both statuses fail health. Preserve the last files
and investigate before retrying. Never delete a prior to bypass a refusal.

A `current` pair reports both `barbell_states`. Warmup holds $500 cash
until 55 crypto days and 60 ETF sessions have completed. A consistent
`breaker_halted` receipt records one trip and may still show a holding
awaiting an eligible exit. Check the states even when the files are healthy.
Wire values at the $425 or 15% threshold without a trip fail closed.
The probe checks receipt consistency only. It cannot prove historical tape
identity across cutoffs, an actual timer tick or qualification.

### Daily LowVol lifecycle review

The offline `gelt-barbell-lifecycle.timer` requests 00:25 UTC every day
without catch-up. The 00:15 forward oneshot may run for 15 minutes.
`After=gelt-shadow-barbell.service` orders the jobs when both are queued,
so lifecycle may wait until 00:30. It does not start a missed predecessor
or guarantee success. No manager operation or activation is authorized.

The service selects the ETF digest with `--barbell-inputs` and requires
`--barbell-published` to confirm both current receipts against that day’s
ETF and crypto tapes. The default LowVol pair in `barbell-forward/` is
`barbell.forward.json` (fixed) and `barbell.invvol.forward.json` (InvVol).
Conjunction and signed-variance files are outside this clock. If fixed
publishes at 00:24 and inverse is missing or still yesterday’s at the
00:25 check, expect refusal. Preserve the existing report. Investigate
the predecessor and both pins before any separately approved retry.

`eval-barbell-lifecycle` independently replays both books. Its first write
creates `barbell-lifecycle/barbell.lifecycle.json`. The evaluator only
creates new files, so later runs stage privately under the same directory
and atomically replace the report on success. A failed run can leave an
old file. Never interpret its presence or mtime as proof of a tick.

Both probes accept an absent report without evidence of readiness.
When present, `--all-clocks` reports `checks.barbell_lifecycle`. Require
an owned 0700 directory and an owned single-link 0600 regular file of
1–65536 bytes. Both probes require today's UTC midnight cutoff, locked
shadow-only unqualified metadata and the fixed and InvVol receipt hashes
and tape pins. Yesterday's report fails from midnight, including before
00:25. These read-only checks do not replay the tapes. Inspect the actual
book actions for cooldown or demotion. No action permits trading.

### Offline watch and barbell bench

Use an absolute path `bin` to a reviewed `gelt-shadow-fleet` binary and
an absolute directory `private` for disposable synthetic inputs. Use
link-free 0700 directories outside Git and single-link 0600 files. Keep
`output/` separate from `series/`. Run the examples in Bash with both
variables set. The example spot, cash and fee are synthetic.

```bash
(
    set -eu
    umask 077
    : "${bin:?set the reviewed binary path}" "${private:?set the offline workspace}"
    /usr/bin/env -i "$bin" -op sync-options-watch \
        -dir "$private/series" -observed-at-file "$private/observed.txt" \
        -watch-out "$private/output/watch.txt" -root SPY -spot 101 -cash 250 -fee 0.65 -close-dte 2
)
```

Use one SHA-256-named JSON capture per consecutive pinned NYSE session,
starting with the entry. If two captures exist on a date, select one with
verified observation evidence in a separate series and preserve both
originals. Duplicate dates fail. Use 1–256 captures, at most 8 MiB each
and 128 MiB combined. Supply exactly one `<digest>.json=<RFC3339Nano-UTC>`
line per file in the 32 KiB sidecar. The instant must match its UTC date.
Keep the same entry parameters and full history on every sync.

`sync-options-watch` can start with one capture. It replaces only the
dedicated watch file. Expect two sorted OCC lines while open and one LF
when closed. Verify `active_watch_count` and the indicative receipt.
A failed command needs inspection before reuse. The separate
`replay-options-snapshots` command requires at least two captures and
can liquidate at tape end. The supplied collector template does **not**
consume this watch automatically. Passing `-watch-file` to
`collect-options` requires separate online authorization.

```bash
(
    set -eu
    umask 077
    : "${bin:?set the reviewed binary path}" "${private:?set the offline workspace}"
    /usr/bin/env -i "$bin" -op replay-barbell500-bench \
        -etf-tape "$private/etf.json" -crypto-tape "$private/crypto.json" \
        -out "$private/output/bench.json" -enforce-breaker
    sha256sum "$private/output/bench.json"
)
```

Supply the two aligned synthetic barbell tapes described in
[FLEET-704](../specs/FLEET-704.md). Use a new output filename each time.
Compare the stdout digest with the file hash and verify
`enforce_breaker=true` and three stress tiers. Both exercises require
`NOT_QUALIFIED`, `tier3_locked=true` and `ROUTE_SHADOW_ONLY`. Neither
command collects data, places orders or authorizes activation.

### Daily crypto schedule

The timer requests a daily collection at 00:05 UTC. Successful completion
queues the finite forward job. The console independently reads the published
pair through `state/forward/current`. Only the collector needs outbound access.
The service commands clear the application environment. Keep the user manager
free of secrets too. Never pass `-paper` (even false), a journal, credentials
or alternate endpoints. Losing `-spine` would select a different feed.

### Owner prerequisites

- Confirm the exact reviewed binary and unit hashes, offline recovery drill,
  private user manager, sandbox enforcement, no preexisting names, aliases,
  overrides or drop-ins, and free loopback port 8090. Require systemd with
  OnSuccess support (249+) and working user namespaces. Stop on any conflict.
- Use an already provisioned owner-only, link-free local directory
  `%h/.local/state/gelt-shadow` under the user manager’s home. Require its
  state directory base to resolve to `$HOME/.local/state`. See the
  [staging recipe](../specs/FLEET-661.md) for an exclusive fresh setup.
  It must be outside every Git checkout, including home-directory repositories.
  If this location is unavailable, hold installation. Use 0700 directories,
  a reviewed 0700 executable named `gelt-shadow-fleet`, a private `units/`
  copy of all fourteen pinned templates, private `manifests/`, and initially empty
  `tape/` and `state/` directories. No other writers. Only the tape directory
  is declared writable for collection and only state for the spine via
  StateDirectory under ProtectSystem=strict. Confirm actual write access
  and isolation before use. No host security settings need changing.
- Supply `start.utc` as one fixed opening boundary such as
  `2026-12-01T00:00:00Z`, reviewed for complete coverage across all six products.
  Keep it unchanged across restarts. Stage only the two v4 files in
  `cmd/gelt-shadow-fleet/manifests/daily/`. Expect btc-daily and eth-daily.
  The five v3 files in the parent are for replay and cannot enroll here.
- Require `tier3_locked=true`, the 0.000207247 BTC floor, shadow routes only
  and zero paid calls. Confirm stop authority, incident contact and monitoring
  before installing. Each block below requires the corresponding owner approval.

### Owner installation and first start

In Bash from the same reviewed root, link only the four named units. Inspect
the effective commands and isolation before approving launch.

```bash
( d="$HOME/.local/state/gelt-shadow/units" && python3 -IS ops/fleet/healthcheck.py --templates "$d" && systemctl --user link "$d"/gelt-shadow-{collect.service,collect.timer,forward.service,cobalt.service} && systemctl --user daemon-reload && systemctl --user cat gelt-shadow-{collect.service,collect.timer,forward.service,cobalt.service} )
```

Only after inspection and approval, start after 00:05 UTC. This performs an
actual public GET collection. Keep the manager running for scheduled ticks.
This command deliberately makes no boot enablement change.

```bash
systemctl --user start gelt-shadow-collect.service
```

Wait for the queued forward job to finish. Verify both completion times
and results, then require fresh, healthy exports before approving the timer
and console. Run from the reviewed root.

```bash
systemctl --user show -p Result -p ExecMainStatus -p ExecMainExitTimestamp gelt-shadow-{collect,forward}.service
python3 -IS ops/fleet/healthcheck.py --shadow-root "$HOME/.local/state/gelt-shadow"
```

After the owner accepts those checks, start the two continuing units.

```bash
systemctl --user start gelt-shadow-collect.timer gelt-shadow-cobalt.service
```

### Owner health check

Run from the reviewed root.

```bash
systemctl --user is-active gelt-shadow-collect.timer && systemctl --user is-active gelt-shadow-cobalt.service && systemctl --user show -p Result -p ExecMainStatus -p ExecMainExitTimestamp gelt-shadow-{collect,forward}.service && python3 -IS ops/fleet/healthcheck.py --shadow-root "$HOME/.local/state/gelt-shadow"
```

Require recent exits with Result=success and ExecMainStatus=0 for **both**
oneshots. The show command only displays those fields. Confirm the expected
strategy set and actual cards by reviewing `http://127.0.0.1:8090/api/state`
locally using GET. HEAD is also allowed. Never expose the listener via a proxy.
The offline probe checks disk, conserved books, yesterday's UTC opens,
today's close generation, matching replay inputs and locked shadow routing.
It makes no requests and cannot attest listener availability, tape authenticity,
SQLite integrity, installed units or user-manager health. Missing, stale,
mixed or unavailable evidence means hold and investigate. Expect stale status
from midnight until publication. The legacy PID probe is for the separate
forward v1 daemon export.

The spine exits after one finite array. Repeated intact prefixes can resume
against the same SQLite history. This schedule provides no continuous streaming guarantee.
After a manager restart the owner must relaunch the units. The persistent
timer can request one catch-up activation on restart. Keep track of missed
days, clock drift and failed jobs. The collector clips to closes at least
one minute old and refuses gaps. Rehearse a new generation before reaching
3,650 frames, 16 MiB, disk pressure or job timeouts. Never truncate the tape,
backdate receipt times, treat replay as live execution or reset a failed book.

### Owner rollback

Stop scheduling first. Stop collection before stopping any queued forward
job, then stop the console. Leave the linked files and every generation
intact for inspection. The final command displays status for manual review.

```bash
systemctl --user stop gelt-shadow-collect.timer && systemctl --user stop gelt-shadow-collect.service && systemctl --user stop gelt-shadow-forward.service gelt-shadow-cobalt.service && systemctl --user show -p ActiveState -p SubState -p Result gelt-shadow-{collect.timer,collect.service,forward.service,cobalt.service}
```

Confirm all four are inactive, no jobs are queued and the port is closed.
A submitted SQLite transaction can finish during shutdown. Preserve the
entire quiescent tree and reconcile the last commit before a separately
approved restore into fresh staging. Never rewind the cursor in place.
