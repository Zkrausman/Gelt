# BTC/USD and ETH/USD paper shadow operations

**Disabled.** This is the owner runbook for the [FLEET-460 observer](../docs/specs/FLEET-460.md).
The repository supplies two static units. Neither has an install target. No
setup script installs them. Keep the legacy `gelt-shadow.service` separate.

## Before a supervised release

1. Retain the reviewed Git revision, tree, exact-head review, required CI
   and merged master receipt. Rebuild on the accepted clean Linux source
   with the recorded Go toolchain. Discard any test overlay. From the
   checkout root in a private build directory selected via `OUT`, run

   ```sh
   git status --porcelain
   git rev-parse HEAD 'HEAD^{tree}'
   CGO_ENABLED=0 go build -p 2 -trimpath -buildvcs=true -o "$OUT/gelt-crypto-shadow" ./cmd/gelt-crypto-shadow
   go version -m "$OUT/gelt-crypto-shadow"
   sha256sum "$OUT/gelt-crypto-shadow" deploy/gelt-crypto-shadow.{service,timer}
   ```

   Require a clean worktree, `vcs.modified=false` and the exact merged
   revision. Record binary and unit hashes again at the destination.
   A PR build is a different release even if its tree matches.
2. Under [FLEET-467](https://linear.app/geltagentictrading/issue/FLEET-467/owner-gate-approve-stage-2-247-btcusd-and-ethusd-paper-soak),
   require FLEET-458 Done and a merged FLEET-460 readiness build with
   independent Astra review and green CI. Verify paper-only configuration,
   restart and lockout rehearsal, budget and overrun checks, and rollback.
   Zack authorized one conditional, supervised, read-only soak and scoped
   setup. Keep both units off until all gates pass and the coordinator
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
   and ETH/USD observation may use the narrower proof below. It authorizes
   no paid work, order or further run. If the proof fails, keep the timer
   off or halt both units. Do not fall back to a different build or mode.

## Proof for the single read-only observation

Have an independent reviewer verify and retain the following before setup.
Keep the evidence private. Require independent review and green CI for
both the runbook change and the runtime. Check that this change touches
only this file and `docs/specs/FLEET-460.md`. Use the **original
merged runtime** in step 1, with Go 1.26.12, Linux amd64 v1, no overlay,
extra flags or substitutions. Compare a fresh clean rebuild byte for byte
with the staged binary and check all SHA-256 values again after installation.

| Release input | Required value |
| --- | --- |
| Runtime revision | `c646643612f98b2cfbea1ad9384bdf31a74457cf` |
| Git tree | `47f57b6b2e87748a41fb5e3c666ace1609ee3dec` |
| `gelt-crypto-shadow` | `2dd9ce11155aabfba60b06ea7ba77efe3db49cd77e43fa1309fc60dc5f1fd611` |
| `gelt-crypto-shadow.service` | `1bea8b8f81366c5e2e0202fd377359e4df57165f4e1a22b1725e2758f9f1026d` |
| `gelt-crypto-shadow.timer` | `fc1db8381e2eb5652a5e48bd8ca752b6b9d72fc6108a8abcbc53da011914e330` |

1. Inspect the [entry point](../cmd/gelt-crypto-shadow/main_linux.go),
   [command](../pkg/ai/crypto_shadow_linux.go), package initialization,
   function values, transports and [ledger](../pkg/ai/crypto_shadow_state_linux.go)
   against the executable. Use `CGO_ENABLED=0 go list -deps ./cmd/gelt-crypto-shadow`,
   `go tool nm`, `go tool objdump` and `readelf -lWd`. Account for
   inlining and indirect calls. Require a static executable with no reachable
   model credential reader, reservation creation, model dispatch, order
   submission, cancellation, plugin, shell, listener or selectable transport.
   The linked [webhook worker](../pkg/notify/notify.go) waits for a queue
   item. Verify neither enqueue method has a caller in this program.
   Neither an import list nor a symbol search alone establishes reachability.
2. Exercise **these same bytes** in an isolated network namespace with
   only loopback, private TLS fixtures for the two exact hosts, fake paper
   credentials and disposable state. Retain process/connection traces,
   sanitized request and exit counts, and before/after ledger comparisons.
   Require direct HTTPS GETs. Reject proxying, redirect following, retries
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
   restart and lockout gates in this runbook.
4. Bound the observer's **additional model exposure at zero**. Its private
   fresh ledger must stay free of model activity. Use the checks below
   immediately after preparation, around restart, between completed runs
   and at stop. Existing recovery code can settle a previously consumed
   receipt. Never admit a populated budget ledger under this proof.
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

Keep `approval.json` root-owned, group `gelt-crypto-shadow`, mode 0440.
The exact wire contract is [shadowApproval](../pkg/ai/crypto_shadow_approval_linux.go).
Use compact Go `encoding/json` field order with all fields present, optional
final LF, no aliases or extra fields, and UTC timestamps ending in `Z`.
Label the private evidence **single FLEET-467 observation**. Match the
fields in wire order. Only the three budget amounts are integer
micro-USD. Keep equity as the exact USD string. An independent reviewer
must verify every row.
Do not create a real record if a fact is missing, disputed or stale.

| Fields in order | Independent evidence required |
| --- | --- |
| `authority`, `revision`, `mode` | Owner decision for `FLEET-467/paper-observation-only`, original clean runtime revision above and literal `paper`. Match all three artifacts and the effective units. |
| `paper_base`, `paper_account`, `flat_equity_usd` | Exact `https://paper-api.alpaca.markets` with optional `/v2` and trailing slash. Privately match the approved lowercase UUID and positive equity string to fresh, unblocked ACTIVE USD reads. Require no positions or open orders and account for any late fees. |
| `from_utc`, `until_utc`, `utc_month` | Trusted clock, inclusive start and exclusive end, exactly 24 supervised hours in one UTC month. End no later than the next month's start. Include the stop plan and supervisor. |
| `evidence_sha256` | Independently recompute the nonzero lowercase SHA-256 of the reviewed private evidence bytes, including scope, artifacts, account, fees, time, liability inventory and rollback. |
| `feed_approved_no_extra_charge` | Current entitlement and fee terms for both pairs and the scheduled public reads, plus paired freshness checks. |
| `exclusive_writers` | Dedicated paper account, credential and state custody, one supervisor and exclusion of other account or ledger writers for the interval. |
| `liabilities_complete` | Independently reconcile prior local receipts and other attributable gross charges, including pending or in-flight work. Require a complete inventory with no unresolved holds. A zero-cost observer cannot establish earlier or outside usage. |
| `enforcement_lag_covered` | Bound any delayed prior or outside exposure independently. Prove from the artifact and custody that this run cannot originate or queue billable work, including on restart. |
| `no_overrun_or_pause` | Review existing settlement, hold, pause and incident evidence. Require no overrun or pause. Verify the fresh ledger separately after preparation and throughout the run. |
| `prior_local_microusd` | Carry the independently settled December Stage 1 **3,135 micro-USD** once plus any additional verified local gross liabilities. Do not deduct credits. |
| `outside_microusd` | Bound all other attributable gross liabilities once. Zero requires independent exclusion of such charges. Never infer zero from a missing report or the executable alone. |
| `aggregate_limit_microusd` | Use `100000000` as the hard policy ceiling for this observation. Verify strictly positive room under both the $90 local cutoff and $100 aggregate cap. |

This narrower proof changes which evidence is accepted for the
observer's **incremental** exposure only. It does not change the parser.
All five booleans must be true. It checks canonical fields, digest format,
the active UTC month and window, and positive room. It cannot verify the underlying record or enforce a 24-hour duration.
Reopen checks the saved approval commitment. An independent reviewer
must enforce the remaining conditions. Missing support for **any**
assertion blocks even this observer.

Include every charge sharing the cap from UTC month start through
the approved end, across projects and callers. Independently bound
pending and delayed charges and exclude concurrent spend throughout
the run. An expired exclusion cannot cover a later interval. Only
independently proven disjoint usage may be left outside the inventory.
Conservative upper bounds suffice. Do not claim exact account-wide
usage or a provider cutoff from this proof. Apply step 4 in full to
any model-enabled or spend-capable action.
Never edit the approval to restore headroom or rotate to empty state.
Halt on changed evidence, expiry or a month boundary.

## Authorized owner procedure only

Before installation, complete the independent proof and private checks.
Require scoped setup authority and a trusted operator session with a
working noninteractive rollback for the entire interval. A policy listing
or expiring password cache alone is insufficient. Keep both units off.
Stop on any failure and retain each exit status.

After authorized installation verify the destination hashes and unit
files. Check that no overrides or pending starts exist before reload.

```sh
systemd-analyze verify /etc/systemd/system/gelt-crypto-shadow.{service,timer} &&
  sudo -n systemctl daemon-reload
```

Verify the loaded fragments, empty drop-in lists, fixed command, credential
sources, service identity, static schedule and inactive state. Recheck
both rollback permissions. Agree on the exact UTC start, exclusive end,
supervisor and stop plan with the coordinator. Within the approved window
use the named identity for **one-time** preparation. The service never
prepares state.

```sh
sudo -n -u gelt-crypto-shadow /opt/gelt/bin/linux/gelt-crypto-shadow --prepare
```

Require the `prepared` receipt and independently verify the revision,
private state and zero budget activity. Setup ends with both units off.
Wait for the coordinator to confirm monitoring is armed. Only then,
within the approved window, start the timer. Plan enough time before
the first trigger for preparation and after the last for completion. Never enable it at boot.

```sh
sudo -n systemctl start gelt-crypto-shadow.timer
systemctl show gelt-crypto-shadow.timer -p ActiveState -p NextElapseUSecRealtime -p LastTriggerUSec
systemctl show gelt-crypto-shadow.service -p Result -p ExecMainStatus -p InvocationID
journalctl --utc -u gelt-crypto-shadow.service --since "$FROM_UTC" --until "$UNTIL_UTC" -o cat
```

Bound the journal query to the approved interval. The static timer has no
boot enablement, catch-up or immediate retry. A supervised restart within
the approved month reuses the same identity, version, approval and state.
Stop the timer, wait for the current one-shot to exit, retain the cursor
and check the account, exposure and evidence before starting that same timer
again. Rehearse between triggers without losing a slot or adding reads.
Never prepare again or restart after a safety halt.

Keep one private receipt per invocation with the UTC trigger and end, unit
result, exact release hashes, read outcome, shared slot end, BTC and ETH
receipt times, bar ages, paper reconciliation, budget coverage, halt state
and reason for any gap. Check the private `stage2.sqlite` read-only after
stopping writes. A nonzero or missing `account_pending` may mean that an
interrupted read concealed a contradiction. Keep the timer stopped, preserve
the state for owner reconciliation and never clear the marker manually.
Compare the cursor, count and last recorded local gross to the paired rows
and the reviewed prior bound plus settled spend. Require `settled_floor`
to equal the monthly Stage 2 spend and `reservations` to match the number
of surviving reservations. Use these read-only queries.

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
count. Require unchanged reviewed gross and headroom in every receipt.
Halt on a missing row, query failure or drift. Never reuse this evidence
for another campaign or extend the run to make up a gap.

Require exactly one row per scheduled slot for continuous coverage (288 for
a full UTC day), strictly increasing by 300 seconds, both closes, valid
timestamps and positive headroom. An `already_recorded` exit is a duplicate
suppression, never a second observation. A blocked, skipped, failed or lost
invocation is an evidence gap until reconciled to a durable receipt. Retain
private evidence under custody. Share only revision, UTC window, counts,
ages, sanitized state and fixed reason codes. Do not share prices, account
data, paths, identities, private digests, raw responses or journal dumps.

## Safety halt and rollback

At the exclusive end or any broken gate, stop both units from a trusted
operator session. **If binary, path, unit or state custody is in doubt,
skip the latch and go directly to the stop block.** Never run an
untrusted executable. Treat a skipped latch as unconfirmed.

Only with custody intact, recheck the root-controlled path and bytes
before the bounded latch. Retain its exit status and private receipt.

```sh
bin=/opt/gelt/bin/linux/gelt-crypto-shadow
expected=2dd9ce11155aabfba60b06ea7ba77efe3db49cd77e43fa1309fc60dc5f1fd611
halt_rc=125
if test -f "$bin" && test ! -L "$bin" && test -x "$bin" &&
   test "$(realpath -e -- "$bin")" = "$bin" &&
   test "$(stat -c %u:%h -- "$bin")" = 0:1 &&
   stat -c %a -- "$bin" | grep -Eq '^(755|750|555|550)$' &&
   test "$(timeout -k 1s 3s sha256sum < "$bin")" = "$expected  -"; then
  halt_rc=0
  timeout -k 2s 15s sudo -n -u gelt-crypto-shadow /usr/bin/timeout -k 2s 10s "$bin" --kill-switch || halt_rc=$?
fi
printf 'halt=%s\n' "$halt_rc"
```

**Always run this independent stop**, even on a timeout, skipped latch,
missing receipt or failed integrity check.

```sh
stop_rc=0
timeout -k 2s 30s sudo -n systemctl stop gelt-crypto-shadow.timer gelt-crypto-shadow.service || stop_rc=$?
printf 'stop=%s\n' "$stop_rc"
systemctl show -p Id -p LoadState -p ActiveState -p SubState gelt-crypto-shadow.timer gelt-crypto-shadow.service
```

Require both units loaded and inactive, both command exits zero,
a matching `halt_latched` receipt and both durable latches set. If stop
is uncertain, use the independent operator immediately. If any check
fails, keep supervision stopped, withdraw approval under owner custody
and escalate.
A stop never cancels anything or confirms the account is flat. Reconcile
open exposure independently. Preserve the database, control, locks and
incident evidence.
Retire the reviewed units and binary from use under the owner’s change
procedure. Never delete state, unlock by hand, restore a stale database,
start an older binary against this ledger or use the legacy daemon as a
fallback. A new release or clearance requires separate review.
