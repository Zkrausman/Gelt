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
   Keep services and credentials untouched until Zack separately authorizes
   Stage 2. FLEET-460 stays open through that decision and requires genuine
   paper soak evidence for completion. This read-only observer cannot
   place orders, call a model or authorize spending.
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
4. Require reviewed evidence of **gross** exposure covering the entire
   approved interval in one UTC month. Include every prior local liability
   (including the separate Stage 1 campaign), any outside liability,
   enforcement lag and exclusion of concurrent spend. Verify the independent
   provider backstop of at most $100. A balance, alert, reported zero, credit
   grant or one successful smoke cannot establish this. Unknown liability,
   unresolved holds, an overrun or a missing bound blocks release. Never
   open, copy, repurpose or reset the Stage 1 database or dispatch marker.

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
Record the following **only** in the independently reviewed private release.

| Fields in order | Required meaning |
| --- | --- |
| `authority`, `revision`, `mode` | Owner authorization `FLEET-467/paper-observation-only`, exact 40-hex clean build revision, `paper` |
| `paper_base`, `paper_account`, `flat_equity_usd` | Exact `https://paper-api.alpaca.markets` with optional `/v2` and trailing slash, approved lowercase account UUID and exact positive equity string |
| `from_utc`, `until_utc`, `utc_month` | Inclusive start, exclusive end no later than next month’s start, same `YYYY-MM` throughout |
| `evidence_sha256` | Nonzero lowercase SHA-256 of the private reviewed record covering the account, project, approvals, caps, fees, clock and window |
| `feed_approved_no_extra_charge`, `exclusive_writers`, `liabilities_complete`, `enforcement_lag_covered`, `no_overrun_or_pause` | Explicit booleans. Every assertion must be established independently and true throughout the interval |
| `prior_local_microusd`, `outside_microusd`, `aggregate_limit_microusd` | Nonnegative integer upper bounds outside the new ledger, then the verified positive ceiling. Include prior Gelt exposure once in local and all other gross exposure once in outside |

The hash pins the reviewed inputs. It cannot establish the truth of their
contents. Any change, expiry or month boundary stops admission. If the
underlying facts change, halt immediately. Do not edit the approval to
restore headroom or rotate to an empty ledger.

## Authorized owner procedure only

After the above gates and separate authorization for provisioning and
activation, verify the two reviewed units at their final paths. Use the
named identity for the **one-time** offline initialization. Preserve the
exit status and the `prepared` receipt. The service never runs preparation.

```sh
systemd-analyze verify /etc/systemd/system/gelt-crypto-shadow.{service,timer}
sudo -u gelt-crypto-shadow /opt/gelt/bin/linux/gelt-crypto-shadow --prepare
```

Stop on any failure. Independently validate intact private state and
the exact approved revision before the authorized timer start. The
following commands apply only to that authorized window.

```sh
sudo systemctl daemon-reload
sudo systemctl start gelt-crypto-shadow.timer
systemctl show gelt-crypto-shadow.timer -p ActiveState -p NextElapseUSecRealtime -p LastTriggerUSec
systemctl show gelt-crypto-shadow.service -p Result -p ExecMainStatus -p InvocationID
journalctl --utc -u gelt-crypto-shadow.service --since "$FROM_UTC" --until "$UNTIL_UTC" -o cat
```

Bound the journal query to the approved interval. The static timer has no
boot enablement, catch-up or immediate retry. A supervised restart within
the approved month reuses the same identity, version, approval and state.
Stop the timer, wait for the current one-shot to exit, retain the cursor
and check the account, exposure and evidence before starting that same timer
again. Never run preparation on restart. Do not restart after a safety halt.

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
SELECT slot_end, receipt FROM crypto_observations ORDER BY slot_end;
SELECT month, reserved_microusd, spent_microusd FROM ai_monthly_budget;
```

Require exactly one row per scheduled slot for continuous coverage (288 for
a full UTC day), strictly increasing by 300 seconds, both closes, valid
timestamps and positive headroom. An `already_recorded` exit is a duplicate
suppression, never a second observation. A blocked, skipped, failed or lost
invocation is an evidence gap until reconciled to a durable receipt. Retain
private evidence under custody. Share only revision, UTC window, counts,
ages, sanitized state and fixed reason codes. Do not share prices, account
data, paths, identities, private digests, raw responses or journal dumps.

## Safety halt and rollback

Use an authorized operator session with working noninteractive sudo. Bound
the halt attempt so even a stuck lock cannot prevent the service stop.
Stop both units regardless of the latch result.

```sh
halt_rc=0
sudo -n -u gelt-crypto-shadow timeout -k 2s 10s /opt/gelt/bin/linux/gelt-crypto-shadow --kill-switch || halt_rc=$?
stop_rc=0
sudo -n systemctl stop gelt-crypto-shadow.timer gelt-crypto-shadow.service || stop_rc=$?
printf 'halt=%s stop=%s\n' "$halt_rc" "$stop_rc"
systemctl show -p Id -p ActiveState -p SubState gelt-crypto-shadow.timer gelt-crypto-shadow.service
```

Confirm both units are inactive and retain the exit codes, `halt_latched`
receipt and private control state showing both operator and lockout latches.
A failed latch means the halt is unconfirmed. Keep supervision stopped,
withdraw approval under owner custody and escalate. A stop never cancels
anything or confirms an account is flat. Independently reconcile any open
exposure. Preserve the database, control, locks and incident evidence.
Retire the reviewed units and binary from use under the owner’s change
procedure. Never delete state, unlock by hand, restore a stale database,
start an older binary against this ledger or use the legacy daemon as a
fallback. A new release or clearance requires separate review.
