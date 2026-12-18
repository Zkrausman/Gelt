# BTC/USD and ETH/USD paper shadow operations

**Disabled.** This is the owner runbook for the [FLEET-460 observer](../docs/specs/FLEET-460.md).
The repository supplies three static units. None has an install target. No
setup script installs them. Keep the legacy `gelt-shadow.service` separate.

For every release check use the trusted absolute path `READER` to the
[prebuilt offline verifier](../docs/specs/FLEET-486.md) and independent
reviewed manifest values. Keep a clean environment and exclusive artifact
custody. Stop release acceptance on any failed command, missing receipt,
unexpected side effect or mismatch. Never substitute a local Go inspection.

## Separate attended public-data trial · inactive

### Replacement 1 only

Preparation grants no launch authority. Record fresh owner approval for
`replacement-1`, the exact reviewed release and one 24-hour public
BTC/USD and ETH/USD observation. Require owner confirmation that previous
collection has ended. If uncertain, stay offline. This build cannot check
the earlier session and must leave its process, port, tab and marker alone.
The original command line and arbitrary attempt names are refused. Never
change OS accounts, redirect the home, or remove a claim to obtain a retry.

This one-shot viewer provides public bars only. It neither runs the paper
observer nor changes its approval gates. Use only on an approved clean Linux
revision, in a trusted owner session with a private browser profile and local
home. Confirm the anonymous data path is allowed at no cost before actual
use. No credentials, paid fallback, account reads, order submission, model
calls, admin rights, service installation or reboot support are involved.

From the checkout root with cached dependencies, Node 22 and local Chrome,
first verify a clean tree at the reviewed merged revision, matching CI
and release evidence. Rehearse in isolation. This test uses an ephemeral loopback server,
temporary marker, fake clock and synthetic reader. It leaves the trial unused.

```sh
GOPROXY=off GELT_ATTENDED_BROWSER_TEST=fixture-only go test -race -count=1 -v ./cmd/gelt-attended
```

Retain the passing browser and clock results. Set OUT to a private directory
outside the checkout. Build and compare the revision, clean stamp and hash
with review evidence before handing the executable to the owner.

```sh
CGO_ENABLED=0 GOAMD64=v1 GOPROXY=off go build -trimpath -buildvcs=true -o "${OUT:?}/gelt-attended" ./cmd/gelt-attended
"${READER:?}" "${REVIEWED_SHA:?}" "${TOOLCHAIN:?}" attended "$OUT/gelt-attended" "${ATTENDED_SHA256:?}"
```

Only after those gates pass, the owner runs this in a new foreground
terminal under the same trusted non-root account.

```sh
"$OUT/gelt-attended" --attended-public-bars --attempt=replacement-1
```

Check the terminal says **Replacement 1**. Open its single-use private link locally on
the same desktop (including over RDP). Keep the fragment, tab and terminal
private. Use only the new 127.0.0.1:8766 link. Never forward the port.
Verify **Ready**, replacement 1, both markets and zero GET admissions.
Click **Start replacement** once to authorize this attempt. Check the
accepted start and expiry. The exclusive claim creates
`~/.gelt-fleet-460-attended-replacement-1-used` in the OS account home.
A failed claim can consume the attempt. A refused launch, missing
confirmation or occupied port requires operator review. Never retry it
under a different name or address.

Keep the desktop awake and terminal open. Closing a tab does not stop the
collector. Check Start, expiry, advancing supervisor UTC, paired close and
both receipt times. **Observing · Degraded** means the last slot was skipped.
Check the last gap time, asset, reason and consecutive count. The last good
pair stays historical until a complete sample arrives. Collection continues
on the normal five-minute schedule without retrying the skipped slot.
A good pair clears the streak. Total gaps remain visible. Clock faults,
supervision loss, Stop and expiry still end collection. GET admissions
count permitted attempts. Zero model
spend and orders describe this executable's absent capabilities only.
Provider availability and external billing are unverified. Use Emergency
Stop on that desktop or Ctrl+C in the terminal without sudo. A lost tab or
unconfirmed Stop requires terminal fallback. Stopping is pending. Record
the final state, paired count and total gaps privately. The local page stays available
after collection ends until Ctrl+C. Fault, interruption or missing confirmation
cannot prove a full day. On Ctrl+C, allow up to five seconds for pending
warnings and the closing summary or fault report. A timeout exits nonzero and leaves log
completion unconfirmed. There is no automatic retry or restart.

## Before a supervised release

1. Retain the reviewed Git revision, tree, exact-head review, required CI
   and merged master receipt. Rebuild on the accepted clean Linux source
   with the recorded Go toolchain. Discard any test overlay. From the
   checkout root in a private build directory selected via `OUT`, run

   ```sh
   git status --porcelain
   git rev-parse HEAD 'HEAD^{tree}'
   CGO_ENABLED=0 go build -p 2 -trimpath -buildvcs=true -o "$OUT/gelt-crypto-shadow" ./cmd/gelt-crypto-shadow
   "${READER:?}" "${REVIEWED_SHA:?}" "${TOOLCHAIN:?}" crypto-shadow "$OUT/gelt-crypto-shadow" "${SHADOW_SHA256:?}" deploy "${SERVICE_SHA256:?}" "${TIMER_SHA256:?}" "${WATCH_SHA256:?}"
   ```

   Require a clean worktree, `vcs.modified=false` and the exact merged
   revision. Record binary and unit hashes again at the destination.
   A PR build is a different release even if its tree matches.
2. Under [FLEET-467](https://linear.app/geltagentictrading/issue/FLEET-467/owner-gate-approve-stage-2-247-btcusd-and-ethusd-paper-soak),
   require FLEET-458 Done and a merged FLEET-460 readiness build with
   independent Astra review and green CI. Verify paper-only configuration,
   restart and lockout rehearsal, budget and overrun checks, and rollback.
   Zack authorized one conditional, supervised, read-only soak and scoped
   setup. Keep all three units off until all gates pass and the coordinator
   confirms monitoring. FLEET-460 requires genuine soak evidence. The
   observer cannot place orders, call a model or authorize spending.
3. Independently confirm paper credential provenance, the dedicated
   ACTIVE USD account, exact equity string, empty positions and open orders,
   trusted UTC clock and exclusion of competing account writers. Validate
   the current [historical crypto path](https://docs.alpaca.markets/us/docs/about-market-data-api#authentication),
   entitlement, continuous cadence and no additional charge for this use.
   A successful public bar response proves none of the commercial terms.
   Plan separately authorized paper-only reads across UTC midnight and
   weekends. Compare both page times, completed slot and age to the
   30-second schedule and 120-second threshold. Record denials, gaps,
   latency, late revisions and any rate limits. Do not upgrade a plan.
4. Keep the **$90 local cutoff and $100 gross monthly hard cap**. For
   any model-enabled or spend-capable stage require independent evidence
   for the whole UTC month to date and approved interval. Include prior
   Gelt exposure (including Stage 1), all outside and pending liabilities,
   enforcement lag, exclusion of concurrent spend and an independent
   provider backstop of at most $100. Unknown exposure, an unresolved
   hold, missing bound, pause or overrun blocks release. A balance, credit, alert or smoke
   cannot establish the ceiling. Never open, copy, repurpose or reset
   the Stage 1 database or dispatch marker.
5. Only the single owner-authorized FLEET-467 supervised 24-hour BTC/USD
   and ETH/USD observation may use the separate record below. It gives no
   spending or order authority. A failed gate keeps all three units off or
   requires an immediate halt. Never fall back to an earlier build or mode.

## Proof for the single read-only observation

Use the **merged #292 observer with the single-use campaign watch**
at `5e96c67dc76974c9d6561a004f62462a6df6eef7`. The console amendment
keeps that release and its pins. Older releases and PR binaries are ineligible.
Have an independent reviewer attest the following before setup. Retain
a private release manifest with the merged SHA, Git tree, exact reviewed
PR head, both CI receipts, build settings, executable size and all four
SHA-256 digests. Verify against the independent manifest. Never derive
the expected hash from the installed file. No future merge or executable hash can be
pinned by this source document.

| Release input | Required evidence |
| --- | --- |
| `gelt-crypto-shadow` | Step 1 on the accepted merged revision, Go 1.26.12 Linux amd64 v1. Two independent clean builds must match byte for byte. |
| `gelt-crypto-shadow.service` | `ab76d9f688de7a260524ad913673f3ff60947098851c3a8287814334458175ee` |
| `gelt-crypto-shadow.timer` | `d8c12cf9b817529925b0991f1d406bbe57432189e9fa28e27ae0d3ba92876322` |
| `gelt-crypto-shadow-watch.service` | `7c11ebfc3e1ca924ba163d1642e80cc256fa8b0be277f46f0b38491e0fe7e9b5` |

1. Inspect the [entry point](../cmd/gelt-crypto-shadow/main_linux.go),
   [command](../pkg/ai/crypto_shadow_linux.go), package initialization,
   function values, transports and [ledger](../pkg/ai/crypto_shadow_state_linux.go)
   against the executable. Use `CGO_ENABLED=0 go list -deps ./cmd/gelt-crypto-shadow`,
   `go tool nm`, `go tool objdump` and `readelf -lWd`. Account for
   inlining and indirect calls. Require a static executable with no reachable
   model credential reader, reservation creation, settlement, model dispatch, order
   submission, cancellation, plugin, shell, listener or selectable transport.
   The linked [webhook worker](../pkg/notify/notify.go) waits for a queue
   item. Verify neither enqueue method has a caller in this program.
   The [campaign watch](../pkg/ai/crypto_shadow_campaign_linux.go) can send
   only readiness and watchdog notifications to `/run/systemd/notify`.
   Verify its private network namespace, AF_UNIX restriction and absence
   of credential mounts. It has no manager command or subprocess.
   Neither an import list nor a symbol search alone establishes reachability.
2. Exercise **these same bytes** in an isolated network namespace with
   only loopback, private TLS fixtures for the two exact hosts, fake paper
   credentials and disposable state. Retain process/connection traces,
   sanitized request and exit counts, and before/after ledger comparisons.
   For external traffic require direct HTTPS GETs. Reject proxying, redirect following, retries
   and child programs.
   A successful fresh slot reads `/v2/account`, `/v2/orders?status=open&limit=1`
   and `/v2/positions` on `paper-api.alpaca.markets`, then one completed
   `5Min` bar per pair on `data.alpaca.markets/v1beta3/crypto/us/bars`
   without credentials. Check both hosts, query bounds, headers and bodies.
   The shared reader caps pagination at three pages per pair. For count
   one, the first nonterminal page must supply the bar. A second page
   cannot add a bar or advance again. Multiple pages withhold the slot.
   Confirm at most six GETs even if ETH needs a second page. Test
   denials, a stale bar, a contradictory account, a pending check, a
   budget hold, duplicate suppression and a durable halt across cold starts.
3. Check the staged units, then compare effective units after setup.
   Reject drop-ins, extra commands, wrappers, inherited model credentials,
   alternate trust roots, proxies or extra credential sources. Use only
   the two named paper credentials. Verify local custody, rollback access and independent
   supervision for the whole window. Preserve the paper, fee, time,
   restart and lockout gates in this runbook. Use a separate disposable
   Linux manager to exercise the exact units, permit and owner channel.
   Verify normal and vetoed stop, expiration, stalled lock, interrupted
   one-shot, abrupt watch loss, late marker and direct and queued rearm
   attempts. Check the unit states, jobs, PIDs, cgroups, control and
   attempt evidence independently. A successful start exit can mean
   a skipped condition.
4. Bound the observer's **additional model exposure at zero**. Its private
   fresh ledger must stay free of model activity. Use the checks below
   immediately after preparation, around restart, between completed runs
   and at stop. This command refuses even a recorded receipt. It has no
   settlement path. Never admit a populated or migrated budget ledger.
   Missing evidence, any model activity, unexplained change or loss of
   supervision requires an immediate halt and independent reconciliation.

## Private release inputs

Use a dedicated Linux service identity and group `gelt-crypto-shadow`, a
root-controlled executable at `/opt/gelt/bin/linux/gelt-crypto-shadow`,
a durable local filesystem with working flock, SQLite locking and directory
sync, and an empty, canonical, permanently custodied service-owned 0700
directory `/var/lib/gelt-crypto-shadow`. Keep its parent root-controlled.
Do not use ephemeral storage, network mounts, symlinks, snapshots as fresh
state or a second copy of the running ledger. No other process may replace
its files. Review clock, host, storage, power-loss behavior and independent
time synchronization before trusting elapsed time or restart receipts.

Under root-controlled `/etc/gelt-crypto-shadow`, keep `paper-key` and
`paper-secret` as separate root-private, single-line files without newlines.
Only the fixed service reads them through systemd `LoadCredential`. Verify
the service has private read access to its two credential copies under
`/run/credentials/gelt-crypto-shadow.service/`. The
[systemd credential writer](https://github.com/systemd/systemd/blob/v259/src/core/exec-credential.c#L308-L329)
can use service-owned 0400 files or root-owned files with a named read ACL.
The latter must grant read access only to root and this service user.
An ordinary group-readable credential is rejected. Never put values in a unit,
a shell command, logs or the repository. Do not provide any model key.

Keep `approval.json` root-owned, group `gelt-crypto-shadow`, mode 0440,
one link, no additional readers. Keep the executable, units and approval
under canonical root-owned directories without group or other write
access. The service must be able to read the executable and unit files.
The [release check](../pkg/ai/crypto_shadow_release_linux.go) compares
the running inode to the installed path, hashes all four regular
single-link files on each approval check and pins all three unit hashes
in code. Independently check the actual loaded units and service environment.
A file check cannot attest to manager state or authenticate a hostile host.

### Observer v1 approval

Only the owner controls the record. Use compact Go `encoding/json` in
[observerApproval](../pkg/ai/crypto_shadow_approval_linux.go) field order
with every field present, optional final LF, no extra fields or aliases.
The ledger binds the canonical record. Never edit it to renew a window.
A previously issued, unversioned, mixed or paid record is ineligible.

| Fields in wire order | Required evidence and value |
| --- | --- |
| `version`, `authority` | Literal `gelt-crypto-observer/v1` and `FLEET-467/supervised-read-only` for the single approved observation. |
| `revision`, `binary_sha256`, `service_sha256`, `timer_sha256` | Clean merged 40-character Git revision and three exact lowercase SHA-256 digests from the independently reviewed release manifest. |
| `mode`, `paper_base` | Literal `paper` and `https://paper-api.alpaca.markets` with optional `/v2` and trailing slash. |
| `paper_account`, `flat_equity_usd` | Privately match the lowercase UUID and exact positive equity string to fresh, unblocked ACTIVE USD reads. Require no positions or open orders and account for late fees. |
| `from_utc`, `until_utc`, `utc_month` | Trusted UTC instants ending in `Z`, inclusive start and exclusive end exactly 24 hours apart in one `YYYY-MM` month. End may equal the next month's start. |
| `evidence_sha256` | Nonzero lowercase SHA-256 of the independently reviewed private evidence, including all four artifacts, stop directory owner, custody, account, fees, known local exposure, clock, supervision and rollback. Recompute independently. |
| `supervised`, `feed_approved_no_extra_charge`, `exclusive_writers` | All true. Document the supervisor, continuous rollback access, current free entitlement for both pairs and exclusion of other paper or state writers across the interval. |
| `local_no_hold_overrun_or_pause` | True only after independent review of local settlement, hold, overrun, pause and incident evidence. Unresolved local liabilities or a known breach block the run. |
| `known_local_microusd` | Integer gross known local exposure for this month, at least zero and below 90,000,000. Include the December 2026 Stage 1 settlement of 3,135 micro-USD once for that month. Never deduct credits. |
| `incremental_spend_microusd`, `external_exposure` | Required integer `0` and literal `unknown`. Verify the zero increment from the exact artifact, free feed, empty budget and custody. No outside amount, aggregate headroom or provider cutoff is asserted. |

The observer cannot prove outside spending, delayed charges or exclusivity
of other model callers. These remain unknown. Never translate this record
into a paid approval, or treat unknown as zero. Every spend-capable path
still needs the full gross, pending, lag, competing-spend and independent
backstop evidence in step 4, with the $90 local stop and $100 hard cap.
Missing or changed observer evidence, any observed hold or overrun,
loss of supervision or expiry requires a halt. Do not create a real record
from a rehearsal. Never rotate to empty state to clear a block.

## Authorized owner procedure only

Complete the independent proof and private checks first. The owner
authenticates locally for setup, preparation, start and any planned
timer pause. No standing manager grant, cached authorization or sudoers
change is needed for a terminal stop. Stop on any failed step. Record
each exit privately. No setup step starts a unit.

**Remote stop is primary.** Only for this supervised, read-only FLEET-467
BTC/USD and ETH/USD soak, Zack may replace the separate emergency operator
while physically present with a connected monitor and keyboard and a
local terminal ready to use without the remote link. Keep Ubuntu logged
in throughout. The watch cannot detect a remote disconnect.
If either path fails during the run, stop immediately via the remaining
path. Never wait for reconnection or leave the campaign unsupervised.

During authorized setup create **once** an empty, real directory
`/run/gelt-crypto-shadow-stop` mode 0755 owned by the verified ordinary
supervisor, distinct from root and the isolated service identity. Require
root-controlled ancestors with no non-root writes, no added ACLs,
links, nested mounts or other
writers. Refuse any existing entry at the proposed path. Verify ownership
and write access from both ordinary supervisor sessions. Never test by
adding a marker to the campaign directory.

Before the soak, prove the [stop procedure](#safety-halt-and-rollback)
from the actual remote terminal and again from the physical console
with the remote link disconnected. Use separate disposable rehearsals
with identical permissions and the pinned release. Issue each ordinary
stop without sudo. Record independent drain checks within 30 seconds,
both durable latch flags and private state checks. Confirm emergency access without
cached sudo. Restore and verify remote access before starting. Preserve
independent manager inspection and trusted private readback throughout.
Loss of supervision or any reboot ends the run.

After authorized installation repeat the source verification with the
same pins, substituting the installed binary path and `/etc/systemd/system`
for the source binary and unit directory. Require identical receipts.
Verify the operator binary separately at source and destination with
profile `crypto-observer-operator` and its own reviewed binary digest.
Check
for overrides and pending starts before reload. In a trusted operator
session run each command separately, stopping on failure.

```sh
systemd-analyze verify /etc/systemd/system/gelt-crypto-shadow.{service,timer} /etc/systemd/system/gelt-crypto-shadow-watch.service
sudo systemctl daemon-reload
```

Check all three effective fragments, empty drop-in lists, credentials,
identity, fixed commands, static schedule and inactive states. Require
both timer and one-shot to have `BindsTo` and `After` for the watch.
Check notify readiness, 12-second watchdog, SIGKILL, no restart and
24-hour runtime limit. Confirm the stop directory is still empty and
writable only by the expected owner. Verify journal, cgroup and private
receipt access before proceeding.

Agree on the exact UTC window, supervision and stop plan with the
coordinator. Plan the window to start two minutes before the first slot
end and finish two minutes before the corresponding slot end next day.
Allow enough time for preparation and verification before the first
trigger and for completion after the last. Both slot end and admission
must lie inside the window. Within it, prepare **once**.

```sh
sudo -u gelt-crypto-shadow /opt/gelt/bin/linux/gelt-crypto-shadow --prepare
```

Require `prepared`, the expected revision, canonical private state,
zero budget activity and a single private `campaign.ready` containing
the 94-byte campaign commitment. Independently verify the original empty
0600 single-link journal locks and commitment under private custody.
The first 32 bytes are the raw SHA-256 of the canonical approval.
The next 30 bytes are the approved UTC start in the fixed Go layout
`2006-01-02T15:04:05.000000000Z`. The last 32 are SHA-256 over those
62 bytes, ASCII `/account/equity` using
Go `%s` and `%g` for the approved UUID and parsed float64, then ASCII
`/device/inode/ctime_seconds/ctime_nanoseconds` for each lock in order.
Use decimal integers without padding or newline, runner lock then control
lock, as in the [watch](../pkg/ai/crypto_shadow_campaign_linux.go).
Never change their permissions or recreate a file. Require no used or
halt file. Setup ends with all three units off. Wait for the coordinator to confirm
monitoring is armed. Only then, within the approved window, start the
timer once. Never enable boot start.

```sh
sudo systemctl start gelt-crypto-shadow.timer
systemctl show gelt-crypto-shadow.timer -p ActiveState -p NextElapseUSecRealtime -p LastTriggerUSec
systemctl show gelt-crypto-shadow-watch.service -p ActiveState -p MainPID -p InvocationID -p WatchdogUSec
systemctl show gelt-crypto-shadow.service -p Result -p ExecMainStatus -p InvocationID
```

Require an active timer with the expected next tick and one ready watch
with a live PID. Verify that `campaign.used` replaced `campaign.ready`
and carries the same commitment. There must be no `campaign.halt`. Any
ambiguous start is terminal. Follow the stop procedure immediately.
If the manager could not run the watch or the trusted state directory
was unavailable, the permit may still exist. Quarantine it. Never
retry a start or treat the file as evidence of permission.
Record both service cgroup paths. Check bounded journal intervals for
both services during supervision.

A rehearsal may pause **only the timer** between ticks. Let any one-shot
finish, verify the cursor, account, exposure and evidence, then resume
the same timer before the next tick. Require the same live watch PID and
invocation ID, identity, approval and state. No catch-up, extra reads,
re-preparation, watch restart or resumption after a terminal event.
Report a missed slot as a gap.

Keep one private receipt per invocation with the UTC trigger and end, unit
result, exact release hashes, read outcome, shared slot end, BTC and ETH
receipt times, bar ages, paper reconciliation, budget coverage, halt state
and reason for any gap. Check the private `stage2.sqlite` read-only after
stopping writes. A nonzero or missing `account_pending` may mean that an
interrupted read concealed a contradiction. Keep the timer stopped, preserve
the state for owner reconciliation and never clear the marker manually.
Compare the cursor and count to the paired rows. Each receipt must
report the approved known local amount, zero incremental spend and
unknown external exposure. Require zero `settled_floor` and zero
`reservations`. Use these read-only queries.

```sql
SELECT observations, last_slot, account_pending, settled_floor, reservations
FROM crypto_stage2;
SELECT count(*) FROM ai_budget_reservations;
SELECT singleton, paused FROM ai_budget_admission_state;
SELECT (SELECT count(*) FROM ai_budget_dispatches) AS dispatches,
       (SELECT count(*) FROM ai_usage_receipts) AS usage_receipts,
       (SELECT count(*) FROM ai_budget_overrun_latches) AS overruns,
       (SELECT count(*) FROM ai_budget_unquantified_latches) AS unknowns;
SELECT slot_end, receipt FROM crypto_observations ORDER BY slot_end;
SELECT month, reserved_microusd, spent_microusd FROM ai_monthly_budget;
```

For this observer use a consistent read-only transaction while the service
is idle. Require one approved month with zero reserved and spent, one
unpaused admission row (1, 0), zero counts for all five activity and
latch tables, and one control row with zero pending, floor and reservation
count. Require the same approved scope in every receipt.
Halt on a missing row, query failure or drift. Never reuse this evidence
for another campaign or extend the run to make up a gap.

Require exactly one row per scheduled slot for continuous coverage (288 for
a full UTC day), strictly increasing by 300 seconds, both closes, valid
timestamps and unchanged budget state. An `already_recorded` exit is a duplicate
suppression, never a second observation. A blocked, skipped, failed or lost
invocation is an evidence gap until reconciled to a durable receipt. Retain
private evidence under custody. Share only revision, UTC window, counts,
ages, sanitized state and fixed reason codes. Do not share prices, account
data, paths, identities, private digests, raw responses or journal dumps.

## Safety halt and rollback

At the exclusive end the watch stops automatically. On a broken gate
or early stop the ordinary supervisor posts **one** request immediately.
With custody intact, request the durable latch and stop.

```sh
request_rc=0
mkdir -m 0700 -- /run/gelt-crypto-shadow-stop/STOP || request_rc=$?
printf 'stop_request=%s\n' "$request_rc"
```

**If executable, path, unit or state custody is suspect**, use the
following stop-only request instead. Never run an untrusted executable.
A missing or malformed directory, unexpected entry or stop-only marker
vetoes the latch. A late veto cannot undo an already committed write.

```sh
request_rc=0
mkdir -m 0700 -- /run/gelt-crypto-shadow-stop/STOP_ONLY || request_rc=$?
printf 'stop_only_request=%s\n' "$request_rc"
```

Never remove a marker. No request content is read. The watch checks
every second, releases its lease and, only on a trusted ordinary stop
or expiry, consumes `campaign.halt` before waiting for the paper lock.
It rechecks custody and veto under the lock. This file records one
attempt, never proof of success. The standalone `--kill-switch` is for
an intact prepared, unclaimed permit only. It requires the original
locks, explicit control and a trusted owner channel even without the
approval file or database. It refuses after claim, watch loss or a veto. Use the owner channel for an active campaign.
A stuck watch loses its heartbeat.
PID 1 stops both dependent units on watch loss regardless of latch
outcome. The single-use permit prevents rearm even if the marker goes
away. Neither an early request nor a deadline guarantees instantaneous
completion of work already admitted.

**Always verify drain independently**, including after a failed request,
skipped latch or timeout. Record the first observation and repeat within
a 30-second total deadline from request or expiry. Bound each query by
the remaining deadline and retain its exit. Never wait to escalate a
failed request or lost manager. These checks grant no startup authority.

```sh
timeout -k 1s 3s systemctl show gelt-crypto-shadow.timer gelt-crypto-shadow.service gelt-crypto-shadow-watch.service \
  -p Id -p LoadState -p ActiveState -p SubState -p Result -p Job -p MainPID -p ControlGroup -p InvocationID
```

Require all three loaded and inactive, no pending jobs, no surviving
main PIDs and no live processes in either service cgroup. Check the
previously recorded cgroup paths for absence or `populated 0` in
`cgroup.events` on the same mounted hierarchy. Verify no new invocation.
A failed unit is an incident even if drained. If the request failed,
the channel or manager is uncertain or drain is unconfirmed, the
emergency operator (Zack for this exception)
must immediately stop **all three** units and verify again. Never repeat
an uncertain request, restart the deadline or rely on cached authentication.

```sh
sudo systemctl stop gelt-crypto-shadow.timer gelt-crypto-shadow.service gelt-crypto-shadow-watch.service
```

Require successful exits, one matching watch `halt_latched` journal
receipt, consumed permit and attempt, and both `lockout_latched` and
`operator_kill_switch_latched` true in the original private control.
Check pending state and budget again. Missing evidence, skipped or
failed latch, watchdog termination or any other uncertainty leaves the
campaign closed and unconfirmed. Withdraw approval under owner custody,
retain incident evidence and escalate. No automatic or manual retry,
clear, unit reset or alternate binary. A stop never cancels anything
or establishes account flatness. Reconcile separately. Preserve the
ledger, control, locks and campaign files. Retire the release under the
owner's change procedure. Any future release needs separate review.
