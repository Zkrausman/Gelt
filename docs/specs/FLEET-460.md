---
type: Specification
title: FLEET-460 BTC and ETH paper shadow supervision
created: 2026-12-17
status: offline-readiness-candidate
execution_enabled: false
---

# FLEET-460 paper shadow observer

## Attended public-data MVP · separate Linux candidate

### Replacement 1 after #295

The owner requested preparation of a separate one-use replacement. Launch
requires a new owner decision under the [attended runbook](../../deploy/crypto-shadow-operations.md#replacement-1-only).
This revision accepts only `--attended-public-bars --attempt=replacement-1`.
The fixed scope identifies the trial. Authority comes from the trusted
owner terminal and fresh authenticated **Start replacement** click. There
is no external identity verifier. The operator must establish that earlier
collection has ended independently, without probing it from this command.

`cmd/gelt-attended/main_linux.go` binds only 127.0.0.1:8766, rejects an
absent, ambiguous or different Start scope, and exclusively creates and
syncs the replacement-specific directory before any GET. Only that claim
is inspected. No override or restart is available. `observer.html` and
`observer.js` identify the attempt and send the fixed scope with Start.
The existing Stop remains available without a new challenge or scope.

`main_linux_test.go` checks exact argument and request scope, challenge
replay, concurrent claims and cold refusal. The synthetic Chrome fixture
in `tests/research-browser/attended.mjs` passed the labeled Start, durable
temporary claim, degraded reload and Stop checks at desktop and mobile
widths. Frozen-clock session tests passed unchanged. Exact review and
verification logs accompany the local candidate. No launch is claimed.

### Attended session invariants

The owner requested one attended 24-hour market-data trial starting on demand.
This is a separate foreground command. Existing paper supervision, signatures,
release pins, evidence requirements and disabled defaults remain unchanged.
The trial cannot produce a supervised paper receipt or qualify a later stage.

- `cmd/gelt-attended/main_linux.go` serves a private loopback page only with
  the explicit flag in a non-root foreground terminal. One random link unlocks
  a tab. Owner POSTs require the exact Host, Origin and session. Start also
  consumes a challenge younger than five seconds. A single directory creation
  and parent sync precede acceptance. Stop can veto a pending claim.
- `cmd/gelt-attended/session_linux.go` uses the existing credential-free
  CryptoShadowGuard public reader with a single GET admission per asset per
  slot. No broker account, execution, model or service controls are exposed.
  Elapsed Linux boottime and UTC independently cap reads and publication at
  accepted Start plus 24 hours, exclusive. Clock reversal, divergence over
  one second or a supervision gap over ten seconds ends collection early.
  Stop and expiry cancel requests and discard incomplete or late results.
  A pending read keeps status at stopping until it returns. Foreground
  shutdown in `main_linux.go` cancels reads immediately and waits for
  registered workers, including gap warnings, before the closing summary.
  The five-second limit includes the success summary or terminal fault report. A timeout exits nonzero without
  attempting another write to a potentially blocked output stream.
- The scheduler targets UTC five-minute closes plus 30 seconds. A recent
  close up to 90 seconds before acceptance can qualify. Pairs have a
  25-second deadline and a maximum age of 120 seconds from close. No new
  pair starts in the last 30 seconds. A missing, invalid, stale, late, unavailable
  or timed-out sample or a missed slot under healthy supervision records
  one gap. The scheduler continues at the next scheduled close plus 30
  seconds without a retry, partial publication or expiry extension.
  The terminal warning and viewer identify the scheduled close, affected
  asset (or both), bounded reason, cumulative gaps and consecutive gaps.
  Transport errors masked by the reader appear as unavailable. Only a
  complete pair resets the streak and updates last-good prices and times.
- `cmd/gelt-attended/observer.html` and `observer.js` adapt the standalone
  Observer layout with its original stylesheet embedded by
  `v2/web/components/observer_style_linux.go` and tracked in
  `v2/IMPORT-MANIFEST.json`. The viewer runs independently of Next and the
  worker. Times are displayed to seconds. Only the Go clock authorizes work.

### Offline verification and review scope

The race-enabled `main_linux_test.go` and `session_linux_test.go` in the
command package cover owner controls, stale or concurrent Start, durable
refusal, clock faults, malformed receipts, pending Stop and expiry, plus an
accelerated arbitrary-start day with 288 synthetic pairs. Frozen-clock
and blocked-writer shutdown regressions cover warning order, fault reporting,
timeout, recovery, repeated gaps, redacted logging, a missed slot
with healthy supervision, a transient receipt clock reversal, age and deadline rejection, and pending expiry. The opt-in
`tests/research-browser/attended.mjs` check passed in Chrome at 1360 and 390
pixels with synthetic prices, degraded reload retaining the previous pair, Stop and disabled restart. Source
inspection covered the fixed GET and denial before transport. Exact revision
reviews and suite receipts belong with the candidate. No provider success,
host readiness, billing evidence or real elapsed run is claimed.

## Existing supervised paper path

The Linux observation command records one BTC/USD and ETH/USD observation on the last
completed five-minute UTC slot. The [owner runbook](../../deploy/crypto-shadow-operations.md)
covers the static timer, custody, authorization, evidence and rollback.
The operation is observation only. It has no signal, options session filter,
OPRA dependency, order route, model transport or automatic clearance.

## Evidence boundary

Base `71d2bb6ce6b5e609999926b4d6f65e02ba9db304` includes the
[offline replay](FLEET-480.md), [crypto reader](FLEET-459.md#crypto)
and [same-month budget recovery](Offline-OpenAI-Advisory-Budget-Boundary.md#fleet-466-same-month-recovery-for-the-shared-ai-budget-2026-12-14).
FLEET-458 is complete. The owner's limited observation approval
does not authorize any model-enabled or paid operation.
The [Stage 1 campaign](FLEET-477.md) and its marker remain outside
this state directory, command, service identity and recovery path.

[PR 281](https://github.com/Zkrausman/Gelt/pull/281) records two completed
bars per pair for 01:50–02:00 UTC on December 15. The BTC and ETH reads
finished at ages 96.569375211 and 101.131593851 seconds. Those individual
public reads establish neither availability at 30 seconds nor account
access, continuing entitlement, absence of charges or a 24/7 soak.

[FLEET-467](https://linear.app/geltagentictrading/issue/FLEET-467/owner-gate-approve-stage-2-247-btcusd-and-ethusd-paper-soak)
requires FLEET-458 Done and the merged FLEET-460 readiness build with
independent Astra review and green CI. The separate owner decision covers
only the supervised read-only run below. FLEET-460 stays open until the
genuine paper soak has complete UTC receipts, verified rights and costs,
real restart and stop evidence, and the applicable independent proof.

## Standalone owner screen

The standalone V2 navigation opens `/observer` on desktop and phone.
One **Start** requests the already approved campaign. **Emergency Stop**
requests an early terminal halt. The existing #292 watch owns automatic
expiry, even when the tab closes. The screen cannot extend, reset, pause,
backfill, rearm or retry the campaign. These controls have no connection
to Mission Control, the order surface, a market API or a model. No actual
operator installation, timer start or supervisory grant is part of this change.

### Timing and coverage

The [owner procedure](../../deploy/crypto-shadow-operations.md#authorized-owner-procedure-only)
places the inclusive start two minutes before a UTC five-minute close.
The end is exclusive, 24 hours later in the same UTC month. Preparation
must happen inside that interval. The UI admits Start only with positive
readiness during the first 125 seconds of the window. The first tick
is 30 seconds after the first close. Start closes five seconds after
that close. Issue and consumption both close at that exclusive boundary. The
operator must consume the request in under five seconds, before the
owner session expires and with more than 24 seconds before the tick.
That leaves time for the 20-second watch startup and initial checks.
A click never establishes a new deadline.

For example, the test window runs from December 18 at 13:58 UTC to
December 19 at 13:58 UTC. A 14:00 UTC click leaves 23 hours 58 minutes.
The first tick is at 14:00:30 UTC and the last at 13:55:30 UTC the next
day. There are 288 distinct slot ends. A 14:00 to 14:00 window does
not match the current two-minute offset. No rounded-up coverage or
automatic extension is allowed. Missing slots remain gaps even after
verified expiry. This example confers no permission to run.

### Owner boundary and local handoff

* The existing default and provider modes cannot use these controls.
  The optional Linux `GELT_MODE=observer-only` entry to `npm --prefix v2 start`
  runs just the existing loopback web and private worker with the offline
  guard. It requires an ordinary user, separate private `GELT_BFF_CONFIG`
  and `GELT_OBSERVER_CONFIG` inputs and no `GELT_WORKER_CONFIG`.
  Both processes must acknowledge their own bind over parent IPC.
  No provider configuration, market process, account lookup, service
  manager command, shell bridge or additional listener is available.
  This starts a UI only. It is not a host launch procedure.
* The existing one-use owner bootstrap, one-hour session, Host, raw
  ingress, same-origin, cookie and CSRF checks protect reads and
  mutations. Local Disconnect clears the session without a provider call.
  Expiry requires owner reauthentication. Neither the page nor
  a phone viewport supplies remote network access or replaces the ordinary
  terminal stop path. The observer page can post only status, start or stop.
  Inputs are empty for status and an opaque run handle otherwise.
  The private hop uses the dedicated BFF service secret to authenticate
  the operation, body, fresh challenge and short expiry with HMAC-SHA256,
  then binds the reply to that request. It never sends the secret or the
  owner cookie to the port. Responses are closed, bounded and uncached.
* The operator privately binds `gelt-observer-ui/v1`, the #292 revision,
  `FLEET-467/supervised-read-only`, a dedicated service secret matching
  the BFF and one window (`run`, `from`, `until`, `knownLocalMicros`).
  The handle is random and independent of approval or account identities.
  Use a fresh, private owner-only directory separate from BFF bootstrap,
  credentials and all real ledgers. The worker accepts compact, canonical
  JSON in single-link 0600 files under 0700 custody. It has no permission
  to generate approval evidence. A fixture injection is labelled on the
  whole screen and cannot be selected by the owner configuration.
* At trusted owner bootstrap issuance derive the Ed25519 public key
  independently from a fresh, uniformly random 32-byte one-use token
  encoded as unpadded base64url. The seed is SHA-256 of UTF-8
  `gelt-observer-session/v1`, one LF and the 43-character token.
  Keep only the public half in the root mandate and the BFF's separate
  `observerWindow` containing `run`, `from`, `until` and `startPublicKey`
  (64 lowercase hex digits). Never use the inbox or browser to source
  the trusted pin. Never reuse the transport secret or campaign handle.
  Only the bootstrap digest and expiry go in the one-use grant file.
  After successful consumption the BFF derives the session signer in
  memory. No signing key is stored in the inbox or any configuration.
  A new session can request a stop without becoming a new Start signer.
* Only an authenticated, CSRF-checked Start can produce the private
  signature. The message is UTF-8 `gelt-observer-start/v1`, LF and compact
  JSON with `run`, `from`, `until`, `issued` and `expires` in that order.
  The last four fields are integer UTC milliseconds. Expiry is the
  earliest of issue plus five seconds, session expiry and the exclusive
  start cutoff. Append `sig` as unpadded base64url. The private worker
  checks the root publication. Go verifies the exact signed bytes against
  the independently pinned key and window before claim and dispatch.
  The owner-written JSON and transport secret alone cannot authorize Start.
* The authenticated operator publishes `snapshot.json` atomically in a
  separate root-controlled directory. The [adapter](../../v2/worker/src/observer.ts) defines the
  precise schema. Timestamps use integer UTC milliseconds except where
  the Go receipt and SQLite cursor use their original formats. The
  supervisor independently checks release, approval, supervision, both
  stop paths, UTC, flat exclusive paper account, free feed, local
  incidents and its own ability to receive the request. All gates and
  an empty, prepared, reconciled state are required to start. A snapshot
  older than 15 seconds, a missing receipt or inconsistent state cannot
  authorize launch. A damaged snapshot still permits an emergency veto.
* The worker syncs exclusive `start.request` and `stop.request` files
  bound to the window and issue time. It never deletes or retries them.
  The synced Start intent needs a separately synced, atomically published
  matching `start.request.committed` and no pending record. The reader
  waits for that commit before touching a potentially partial reservation.
  Stop staging immediately vetoes Start. Only the complete, synced stop
  can prove the request time. The claim
  syncs the directory again before returning. A missing or replaced
  custody directory also vetoes activation.
  Only the foreground operator may create the root-controlled
  `start.claimed` once. The TypeScript `claimStart()` is fixture-only.
  Recheck the stop veto and every real prerequisite at consumption.
  A lost claim, expired request or uncertain start is terminal. The
  supervisor checks vetoes before, during and after launch. A missing
  start cannot defeat a prior veto. The UI inbox is separate from the
  owner's real STOP directory.
* The UI confirms stopped only after an independent stop receipt within
  30 seconds of the original request or exclusive expiry. Require all
  three units inactive, successful exits, no job or process in either
  cgroup, no reactivation, consumed permit, attempt record, matching
  journal, both durable latch bits and reconciled private state including
  pending and budget checks. The root-owned receipt binds `triggeredAt`
  to the original emergency issue time or the exclusive expiry. The
  worker measures from that value to `verifiedAt` and requires an exact
  match with the emergency request or fixed end on every reload.
  Neither the countdown, HTTP success nor a terminal request supplies
  those facts. Follow the independent emergency procedure immediately
  on any ambiguity.
* The host still needs separate owner approval for local operator
  installation and use. The #292 service and three static units remain
  unchanged. The foreground operator below supplies the handoff.
  Do not point the web process at private service state or fabricate
  snapshots. The full [runbook](../../deploy/crypto-shadow-operations.md)
  applies unchanged, including the disconnected-console rehearsal and
  independent rollback. No UI operation grants a policy exception.

### Foreground operator candidate

This is an offline implementation for review. It grants no permission
to install, authenticate or start a campaign. The owner procedure and
its separate checks remain mandatory. The only proposed substitution
is for the **single manual timer start** after all prerequisites.
Never start both ways. If the operator exits, use the independent
ordinary stop procedure immediately. The existing watch still owns
expiry independently of this process, the web session and the browser.

* After independent review and green merged checks, build the **operator**
  from its own clean merged source with Go 1.26.12, Linux amd64 v1 and
  `CGO_ENABLED=0 go build -p 2 -trimpath -buildvcs=true -o "$OUT/gelt-crypto-observer-operator" ./cmd/gelt-crypto-observer-operator`.
  Require the reviewed tree, two matching clean builds and independent
  hashes at the approved destinations. Keep the #292 observer at the
  original pin. The operator checks the two installed executables at
  mode 0755 and the three original units at 0644. No paths or commands
  come from a request. The operator accepts no service, proxy, calendar,
  data, ledger or account override.
* The one-campaign inbox is `/var/lib/gelt-crypto-observer-ui` at 0700,
  owned by the ordinary operator. Use `observer.json` there and a separate
  BFF directory. The fixed outbox `/var/lib/gelt-crypto-observer-operator`
  is root-owned at 0710, group the owner's independently verified private
  primary group. Require no other members, links, added ACLs or writable
  parents. Only root may write its single-link 0440 publications.
  Preserve all receipts and the permanent `armed` tombstone. Never rotate
  directories to clear an incident.
* Independently verify all private evidence before binding a single
  root-only 0400 `/etc/gelt-crypto-shadow/operator.json`. The exact compact
  [mandate schema](../../cmd/gelt-crypto-observer-operator/contract_linux.go)
  requires version `gelt-observer-operator/v1`, the same run handle and UTC
  window, separate identities, reviewed operator digest, `start_public_key`
  from trusted bootstrap issuance, the original observer digest, the
  canonical approval digest, the matching private evidence commitment,
  in-window check time, independently reconciled local monthly calls,
  gross settled microdollars, holds and all nine evidenced gates.
  Include explicit remote and disconnected-console drills, exclusive
  paper custody, clock, feed and cost evidence, the complete release,
  coordinator monitoring and uncached rollback. Declarations cannot
  prove those facts by themselves. Never derive them from a fixture.
  The operator never reads a provider secret, Stage 1 ledger or BFF
  configuration. The owner must retain independent access throughout.
* Only **after** the authorized in-window prepare, independent state
  verification and monitoring handoff, the proposed authenticated local
  foreground entry is `/opt/gelt/bin/linux/gelt-crypto-observer-operator --supervise`.
  Use a dedicated attended terminal. This is a root entry with no grant
  to the web process, no sudoers change and no new service. It rejects
  non-root or detached use. Loss of a remote route is a human stop
  condition even if the controlling terminal remains alive. Only a
  fresh, committed owner Start can request a timer start. Never enable
  boot, restart the helper, or use it for a second campaign.
* The operator checks static units and manager state, owner records,
  file identities and empty cgroups, then confirms the exact first tick,
  same live watch, consumed permit and lease. It launches only the
  fixed timer. Its private read-only child runs under the service UID.
  The child locks the existing journal without recreating it, validates
  the 94-byte seal and control, and inspects the original database using
  one read-only SQLite transaction with the pinned schema, exact month,
  zero budget activity, no pending account check, all prior rows and
  the cursor hash. Only an idle, consistent sample advances freshness.
  The operator preserves the original claim and commit identities and
  checks both sides of a scheduled timer transition. A busy transaction
  requires matching live one-shot evidence. It never advances freshness.
  Manager or state uncertainty remains an incident even if a simultaneous
  veto or expiry subsequently drains. With trusted custody a lost terminal
  requests the ordinary latch and withholds a successful receipt.
  Retain independent per-invocation UTC, journal, feed and gap receipts
  as required by the runbook.
* Emergency Stop uses the ordinary owner identity for one fixed marker.
  On uncertainty the fallback is limited to a stop of all three named
  units. On suspect custody the operator preserves any independent
  ordinary marker and requests only the stop-only veto through a valid
  channel. It never repeats an uncertain write. Each drain sample must
  preserve the previous unit identities and move only toward inactivity.
  The operator verifies cgroups, watch journal, attempt, both latches,
  control and budget, then rechecks the original request and marker.
  A failed or ambiguous result remains unconfirmed. The final verified
  timestamp persists after exit as historical evidence. Never infer
  current host status from it. An expired or disconnected owner session
  cannot replace independent terminal rollback.

### Evidence displayed

The supervisor exports the count, ordered Unix-second slot keys, last
cursor, last SHA-256 and exact latest receipt text from one consistent
idle read. It independently reconciles the entire ledger. The worker
checks count, uniqueness, cadence, bounds, cursor, last hash, exact
revision, known local amount, zero increment, unknown external exposure
and nanosecond order through admission and terminal verification. It
checks the first eligible trigger and the separate 80-second invocation
and 120-second slot limits. Only accepted paired closes, receipt times
and count reach the protected owner. The page distinguishes
the 120-second admission age from current freshness and snapshot age.
No sample is fabricated during a feed or evidence gap.

API usage displays observed run and local UTC-month counts, settled
microdollars and local holds separately from the expected zero cost.
The local month is a timestamped reconciliation as of the private
operator check, with no inference about later outside activity.
Trusted local settlement evidence must include the December floor of
3,135 microdollars. Missing data reads as unavailable, and a hold,
unexplained change or model activity cannot clear a gate. The $90 local
stop and $100 hard gross cap are policy limits, not a balance lookup
or proof of account-wide enforcement. No API call fills a missing value.

### UI change inventory and verification

| Files | Purpose |
| --- | --- |
| `v2/web/app/observer/page.tsx`, `components/Observer.tsx`, `components/Observer.module.css`, `components/WorkspaceNavigation.tsx`, `next.config.ts` | Protected standalone surface, responsive controls and framing restrictions |
| `v2/web/lib/observer-view.ts`, `use-observer.ts`, `connection-bff.ts`, `observer-start.ts` and the view, BFF and navigation tests | Clock, exact display, polling and authenticated request handling |
| `v2/worker/src/observer.ts`, `observer-publication.ts`, `observer-auth.ts`, `observer-contract.ts`, `observer-receipt.ts`, `observer.test.ts`, `contract.ts`, `private-files.ts`, `index.ts`, `service.ts` | Private supervised handoff, admission, readback and named routes |
| `cmd/gelt-crypto-observer-operator/{contract,custody,evidence,main,manager,supervise}_linux.go` | Fixed one-run foreground custody, read-only state projection, manager and drain checks |
| `cmd/gelt-crypto-observer-operator/{evidence,supervise}_linux_test.go` | Disposable ledger, clock, manager, veto and receipt tests |
| `v2/scripts/runtime.mjs`, `runtime.test.mjs`, `start.mjs`, `v2/IMPORT-MANIFEST.json` | Isolated opt-in launch and tracked import inventory |
| `tests/research-browser/observer.mjs`, `docs/specs/FLEET-460.md` | Built browser verification and operational limits |

The isolated browser test uses the real built Next entry and private
worker, disposable state, an explicitly synthetic operator and a
controlled clock. Run after the V2 build and pinned browser test install.

```sh
NODE_ENV=test GELT_OFFLINE_OBSERVER=fixture-only \
  GELT_TEST_BROWSER_PATH="$(command -v google-chrome)" \
  node tests/research-browser/observer.mjs --offline-test-only
```

The UI-only head `352fd330` received independent functional, adversarial
and designated Astra clearance. The three hosted checks passed on that
head. Its Linux V2 run passed 2,389 tests with 28 skipped. The bridge
changes below require their own review and CI.

The first operator integration reproduced and corrected two cases.
An invalid original session date could survive latch verification, and
manager loss at the final readback did not invoke the three-unit fallback.
The disposable SQLite, controlled-clock, permission and manager tests
cover both, the entire fixed window, stale and raced intents, populated
or missing state, skipped latch, missing journal, survivors, clock jumps,
trigger drift and reactivation. The bridge has no application package
dependencies in the production build. Its tests alone import the budget
schema and control writer for disposable state. The 51 focused V2 tests
and the built desktop and phone browser exercises passed.

A private diskless systemd 259 trial used the clean #292 observer, original
units, synthetic TLS responses on guest loopback and a candidate bridge
build. A test-only serial transport carried the two authenticated button
events to the compiled ordinary-owner controller in the guest. It returned
only labelled synthetic status to the standalone browser. Start advanced
through a single accepted pair. Emergency Stop displayed confirmation in
progress before both latches, repeated drain and journal readback were
verified in 3,164 ms from the guest request. The guest independently
reported five fixture GETs, no pending account check, zero budget activity
and refusal of rearm. A separate controlled clock exercised expiry.
This trial used neither host manager access nor an actual paper account.
It cannot qualify the host, network, operator, calendar exception or soak.

Initial local review of `f1b7196` found premature Start visibility,
unowned HTTP startup probes, and missing invocation and sub-millisecond
evidence checks. Regression tests reproduced the premature publication,
spoofable bind, overlong receipt and blocked local logout. The corrected
tests include paused readers across all four sync operations, failure
at each sync, a single successful claim, simulated occupied ports,
exactly 80 seconds and one nanosecond over, and an admission one
nanosecond after independent drain. The 47 focused Vitest cases and
two observer runtime tests passed.

Fresh functional and adversarial review of `53ff940` confirmed those
corrections and rejected an observation that could precede both Start
and the first timer tick. The regression reproduced a falsely displayed
pair without a claim and an early invocation labelled running. A matching
durable claim is now mandatory for nonempty history outside preparation.
The fixed 30-second trigger is checked on raw nanoseconds, including a
late Start, the exact boundary, one nanosecond before and terminal readback.
All 48 focused Vitest tests passed. Two additional occupied-port trials
against the compiled owner launcher sent no HTTP probes to the competing
listener and joined both children. The signed-out 375-pixel Playwright
CLI check made no API requests and recorded no console warnings.

Go 1.26.12 Linux race, vet, build, changed-line lint, four bounded
numerical fuzz targets and text-mode govulncheck with the December 11
cached database passed on the unchanged Go source. Node 22 offline
smoke and the 11-stage protected history regression also passed.
The private operational release remains pinned to #292. This UI patch
does not replace its executable, units, approval or state.

Linux build and browser verification passed with Node 22 on disposable
data. At 1360 pixels the page showed an authenticated, bounded start,
a retained start across reload, stale and fresh paired evidence, 288
pairs, deadline and separately proven drain without a stop POST. At 390
pixels a changed receipt and missing spending evidence withheld values.
Emergency Stop remained usable and did not report success until the
independent synthetic proof arrived. The opt-in built launcher also
refused Start without a supervisor snapshot. The browser saw only
approved loopback resources, with no console warnings or errors after
disabling speculative navigation during the owner flow.

The existing operator, systemd, service identity, credentials, private
approval, actual data, spend, real drain, 24-hour supervision and order
paths were not exercised by this UI test. Delivery review and genuine
campaign acceptance remain separate.

### Signed Start and independent stop review

The initial integration at `4fa154ad` trusted a file writer for Start
and could lose a failed manager query when Stop or expiry arrived.
The operator now independently verifies the authenticated Start signature
against the trusted public pin. Unsigned, altered, wrong-owner and
wrong-operation requests, expired grants and exact-cutoff consumption
cause zero starts. The operator checks the time again at dispatch.
The ordinary emergency veto remains independent of the signing session.

Reviews of `592fee4d`, `016cff8a` and `9689da90` reproduced transient
manager contradictions, a masked unknown result, unexpected one-shot
activity and malformed stop staging. The operator retains positive
identity evidence through startup, mixed samples and drain. A new
service invocation needs a distinct eligible tick. An inactive unit
can clear its IDs. The supervisor checks both sides of the temporary
stop link and rejects a replacement inode. Failed evidence stays
unconfirmed even on a later clean read. Suspect custody selects
`STOP_ONLY`, including at expiry. A late veto cannot undo an already
committed latch. A trusted expiry still needs no marker.

Review of `4e4b7a86` confirmed the signed Start and manager error
corrections and found the emergency request could change while final
proof was being collected. The independent reviews also identified a
partial drain reversing under the same IDs, custody loss during terminal
detachment and an existing ordinary marker masking a later veto. Eleven
Go regressions reproduced these cases. Changing the emergency request
by one millisecond also incorrectly preserved the stopped label.

The correction binds the initial request, the marker and the root-owned
trigger timestamp through the last read and the next browser session.
Each drain read must preserve the preceding identities and states.
Any conflict triggers one fixed fallback and remains unconfirmed. A
trusted ordinary stop and trusted expiry still receive independent
verification.

The focused Go run passed 180 cases and subtests. All 56 focused V2
tests passed. Linux Go race, vet, build, changed-line lint and the text
vulnerability check passed locally. The vulnerability check used the
cached December 11 database.

On `515c59cc` both fresh local reviewers reported no blocker or high
finding. [Go CI](https://github.com/Zkrausman/Gelt/actions/runs/50262651256)
and [both V2 checks](https://github.com/Zkrausman/Gelt/actions/runs/50262651349)
passed. The desktop expiry exercise passed. On a phone-sized viewport
the built UI also withheld confirmation after the emergency timestamp
changed by one millisecond and the page reloaded.

Two clean Linux builds of that foreground operator matched. A protected
browser and a test-only serial relay exercised its signed handoff
against the original #292 observer in a diskless, network-isolated
systemd guest. The first active snapshot arrived 3,418 ms after signing.
Status briefly became unconfirmed while waiting for the first pair, then
showed one accepted pair after five synthetic loopback GETs. Both
latches and drain were verified 3,172 ms after the recorded emergency
request. The guest rejected rearm and reported no pending account check
or budget activity. These intervals exclude browser time before issuance.
They give no host latency guarantee.

Stop staging vetoes Start immediately. The worker syncs the file and
its staging directory before publishing the final name, then syncs
the directory again. The operator verifies the final file identity
and timestamp. It does not attest that the writer's last directory
sync returned. A missing final name withholds emergency confirmation
on reload. There is no reboot recovery claim. Independent rollback,
owner custody and every runbook prerequisite remain mandatory. These
results do not establish real prices, operator readiness or a scored
observation window.

## Single supervised FLEET-467 observation

The [owner runbook](../../deploy/crypto-shadow-operations.md#observer-v1-approval)
defines a separate, canonical `gelt-crypto-observer/v1` record for a
single supervised 24-hour BTC/USD and ETH/USD observation. This change
supersedes the unversioned observer file and deployment pins from
[#290](https://github.com/Zkrausman/Gelt/pull/290). Use the independently
reviewed [#292](https://github.com/Zkrausman/Gelt/pull/292) build at
`5e96c67dc76974c9d6561a004f62462a6df6eef7` with its matching
tree, toolchain, CI and private release manifest. The command checks the
running executable against the fixed installed inode and approved hash.
All three static unit hashes are also compiled in. The approval must be
root-controlled, readable by the service group and bound to a nonzero
private evidence digest. The operator independently verifies effective
units, absence of overrides, credential custody and the underlying facts.

The record requires supervision, exclusive paper and state writers, a
free feed, a clear local history, zero incremental spend and explicit
`unknown` external exposure. It carries the known gross local amount,
including the December 2026 settlement of 3,135 micro-USD once for that
month. At or above $90 local gross the observer stops. It never computes
aggregate room from an unknown value. The $100 gross hard cap, $90 local
cutoff and [full paid gates](Offline-OpenAI-Advisory-Budget-Boundary.md#activation-prerequisites)
remain unchanged for every spend-capable path. They require independent
prior, outside, pending and lag bounds, competing-spend exclusion, no
unresolved holds and a verified provider backstop. The observer record
can supply none of that authority.

Only this command parses this file. Stage 1 uses its own compiled,
reviewed authority and independent ledger. The sealed FLEET-480 replay
retains its own aggregate coverage and settlement rules. No observer
record can be converted to their inputs. Mixed or unversioned approvals
fail before preparation. The single window and each slot end must stay
within one UTC month. An exclusive end at next-month midnight is valid.

## One bounded observation

* With no valid action the command exits 2. `--prepare` creates the
  independent Stage 2 ledger and durable control once. It requires the
  exact clean build, owner record, private empty state root and current
  approved window. It never reads account credentials. Before the watch
  claims the permit, `--kill-switch` can persist an operator halt even
  without approval, working budget or market access. Once claimed, the
  owner channel and manager enforce stop. No action clears a halt.
* `--paper-observe` first checks the owner record and the canonical M18
  control under the process lock. An uninitialized control, unknown latch,
  breaker, reconciliation intent, mismatched identity or changed baseline
  blocks admission. On reopen SQLite uses `mode=rw` and one connection,
  checks the database identity and approval commitment, and never migrates
  or initializes missing records.
* The observer never calls replay settlement or recovery. Bootstrap pins
  the ordered SQLite schema, including a trigger that rejects new
  reservations. Recheck the schema, database identity, approval and
  pristine budget under the writer lock before a read, when clearing
  the pending marker and at publication. A single matching zero month,
  one healthy admission row, empty reservation, dispatch, receipt and
  latch tables and zero monotone counters are mandatory. Even settled
  usage, an interrupted consumed receipt or a duplicate with a hold
  blocks without reconciliation. Unexpected triggers, missing controls
  and lost reservations or settlements also block. Never repair the
  state from an observer process.
* Before the first account read, commit an `account_pending` marker in
  Stage 2. A pending check blocks new invocations and paired commits.
  A completed check without a contradiction clears it. Transient input
  errors still withhold this slot. An interrupted check or a contradiction
  leaves a durable block even if the separate lockout write never completes.
  There is no automatic or command-line reset.
* Release the operator lock for input reads. Accept only the exact HTTPS
  paper origin with optional `/v2` and trailing slash, and fixed, direct
  GETs to `/v2/account`, [open orders](https://docs.alpaca.markets/us/reference/getallorders-1)
  without an asset filter and `/v2/positions`. One open order is enough to
  block. Require two explicit empty arrays and a matching active, unblocked
  USD account with unchanged positive equity. Confirmed exposure or a
  baseline contradiction latches a reconciliation lockout. Once the
  account JSON is structurally unambiguous, check each valid identity,
  status, currency, equity and block flag independently. An explicit EUR
  currency still contradicts the baseline if buying power is missing.
  Incomplete evidence without a contradiction blocks this observation
  and permits a new check on a later slot. No partial snapshot is returned.
  Cap the read deadline at approval expiry and check authority and
  durable lockout before every GET, including subsequent pages. Missing or
  malformed evidence withholds the observation. The options account reader
  retains its approval-level requirement. Credentials never go to data GETs.
* Request exactly one historical US bar per pair through the existing
  public reader. Require valid decimals and chronology, one terminal page,
  identical UTC end, no clock reversal and age at most 120 seconds through
  admission. The guard and bar reader share one checked clock. Each
  transport check must fall between bar request start and body receipt.
  A cycle has an 80-second context. The service bounds process
  startup at 95 seconds and stop at 10 seconds, including a stuck lock.
  A static UTC timer triggers at 30 seconds past each boundary without
  boot enablement, catch-up or in-process retries.
* Under the process lock recheck control, approval, liabilities and cursor.
  Refresh the unchanged flat baseline only from the completed read. This
  control write can survive an interrupted database commit. It grants
  no decision. Both exact closes, timing, known local exposure, zero
  increment and unknown external exposure commit atomically with the cursor
  and latest receipt hash. Reject a future timestamp, changed scope or
  noncanonical latest receipt before suppressing a duplicate or advancing.
  Publishing succeeds only after commit.
  The same slot, even with revised prices,
  exits 0 as `already_recorded` only after the final authority, context
  and time checks. It never publishes a second observation. A successful
  observation, preparation or halt also exits 0. A blocked action exits 1
  with an allowlisted reason. Inspect the database after lost output.

The design assumes an intact private directory, stable local filesystem,
cooperating locks, trusted time, exclusion of independent paper writers and
unchanged private evidence. It cannot detect privileged replacement,
whole-filesystem rollback, forged owner assertions or external changes
between sequential GETs. It does not cross an approval or month boundary.

## Single-use campaign stop after #291

The supervised window stays on one logged-in Linux host. The former
interactive rollback listing gave no proof of uncached stop authority.
A disposable manager also showed that a symmetric conflicting stop target
could be displaced by a later start. This release uses an ordered
dependency on one unprivileged watch instead. No change to sudoers,
account access, timer cadence, provider transport or spending gates.

* After saving the initial control, `--prepare` creates one synced
  `campaign.ready` binding the canonical approval digest, approved start,
  flat account baseline and both original private journal locks. A nonempty root blocks another preparation before
  the store can create a missing lock. On watch entry an
  atomic no-replace rename to `campaign.used` and directory sync consume
  the permit before ancillary lock checks, approval and readiness. Under
  the paper lock the watch checks the account baseline, ledger and pending
  state. After consumption even a rejected start has no reset path. If
  the command cannot enter a trusted private directory or consume the
  permit, keep it off and quarantine the state for owner review.
* The watch holds an exclusive flock. The observer checks the same
  approval and journal commitment, conflicting lease, owner channel and
  absence of `campaign.halt` at every approval gate including each GET and
  paired publication. It checks the locks before calling the shared store,
  including during account reconciliation. Shared probes cannot impersonate
  the exclusive lease.
  The timer and one-shot both require the watch via `BindsTo` and `After`.
  The watch and one-shot refuse manual starts. Only the timer may pause
  and resume with the same live watch. The owner must keep any stop
  request in place. The state directory remains private to cooperating
  processes. A privileged replacement or hostile service identity is
  outside this guarantee.
* The watch sends only readiness and heartbeat datagrams to the fixed
  local manager socket. It has no IP access or credential source. It
  checks UTC, monotonic lifetime, approval bytes, lease and the fixed
  ordinary-owner directory each second. Reversed time, lost evidence or
  any unexpected entry stops supervision without asserting a latch.
  The ordinary owner creates `STOP` to stop and latch, or `STOP_ONLY`
  to skip the write if custody is uncertain. No marker content, command,
  path, arguments or environment enter the control flow from a file.
* At trusted stop or exclusive expiry the watch releases its lease,
  exclusively creates and syncs the shared attempt file, then waits for
  the paper lock. It checks the original release, account, control and
  owner veto again under lock before latching. The original start instant
  is used only for validating custody at expiry. No observation is
  authorized that way. Success requires readback of both durable bits.
  A late veto only protects a write that has yet to pass the locked
  check. The manual switch shares the same attempt fence. It requires
  positive evidence of the intact unclaimed permit, both original locks
  and the existing control, then checks again under lock with the owner
  veto. Losing the used file cannot restore the ready permit. Never retry.
* The manager bounds readiness to 20 seconds, watch stop to two seconds,
  missed heartbeat to 12 seconds and runtime to 24 hours. On any watch
  exit it stops both dependents, including on a skipped, failed or stuck
  latch. The operator independently checks jobs, process IDs, cgroups,
  permit, latch receipt, original control, pending checks and budget.
  An interrupted observer may end failed with no surviving processes.
  This requires intervention and cannot certify a clean stop. The
  [rollback procedure](../../deploy/crypto-shadow-operations.md#safety-halt-and-rollback)
  requires emergency coverage as described below. No reboot continuity is claimed.

### One-campaign console fallback

Remote stop remains primary. For this single supervised read-only
FLEET-467 soak, Zack may replace the second operator while physically
present with a connected monitor, keyboard and ready local terminal.
Before starting, prove both paths without cached sudo, including console
use with the remote link down. Loss of either path during the soak
requires an immediate stop. The same 30-second drain deadline, independent
state checks, durable latch evidence and incident rules apply.

Only [the runbook](../../deploy/crypto-shadow-operations.md#authorized-owner-procedure-only)
and this specification changed. The #292 executable and unit hashes
were checked against the release manifest. Host drills and the real
soak remain outstanding.

### Changed files and verification

* `pkg/ai/crypto_shadow_campaign_linux.go` implements the watch, owner
  channel, lease and bounded single-use latch. `crypto_shadow_linux.go`,
  `crypto_shadow_approval_linux.go`, `crypto_shadow_release_linux.go` and
  `crypto_shadow_state_linux.go` wire the action, permit and release checks.
  `crypto_observer_ledger_linux.go` checks custody before acquiring the
  paper lock for each read and checks the original baseline under lock.
* `deploy/gelt-crypto-shadow-watch.service`, `gelt-crypto-shadow.service`
  and `gelt-crypto-shadow.timer` define the static dependency and containment.
  `deploy/crypto-shadow-operations.md` and this specification record the
  revised procedure. The v1 wire format is unchanged. The compiled watch
  hash is covered by the executable and private evidence commitment.
* `pkg/ai/crypto_shadow_campaign_linux_test.go` exercises contention,
  release pins, lease loss, expiry, veto, rejected start and durable
  no-replay. `crypto_shadow_linux_test.go` supplies the existing synthetic
  transport fixture with an isolated lease check. No production seam
  accepts a caller-selected dependency.

The initial isolated manager trials used the unmodified candidate
`5dec4ce` in Linux 7.0.14 guests with systemd 259.9 as PID 1, no NIC,
no disk and only disposable state. All 11 scenarios completed. Normal
stop, duplicate activation and deadline produced both durable bits.
Stale marker, veto, late veto, revoked approval, damaged control, watcher
loss and two watchdog trials withheld success. A held paper lock during
a scheduled one-shot left a failed service with no live process. Direct
and queued timer starts after termination produced no second campaign.
The deadline trial used a synthetic clock near expiry. None of these
checks represents 24 elapsed hours or a paper account observation.

The initial focused race suite passed 377 tests and subtests with no
skips and focused vet passed. Regression tests reproduced a missing
control being recreated, a late veto being ignored and reuse after an
approval failure at start. The watch now checks custody under lock and
consumes the permit before inspecting approval. All three targeted
regressions passed after correction. Final exact-source review, CI,
installation checks and the actual FLEET-467 window remain separate.


At `4a51bab`, 378 focused race tests and subtests, scoped vet, changed-line
lint and 12 disposable manager trials passed. Both independent local
reviewers then found two high-severity failures. Regression tests
reproduced reuse after restoring a malformed journal lock and a false
halt after a canonical control lost its explicit operator bit, changed
equity or carried invalid dates. The watch now checks directory custody
before the no-replace rename and requires both original private lock
files afterwards. It checks the original baseline, explicit latch,
session date and in-window nonfuture timestamp under lock before the
write. The new refusal tests passed alongside valid breaker and
reconciliation controls. Changed-line lint passed. A re-review applies
to the entire corrected change before delivery.

Both local reviewers confirmed those two corrections on `0d5a30e`.
All 14 guest scenarios completed. A further adversarial review identified
that the shared store could create a missing journal lock before the
observer checked it. Tests reproduced an extra ETH read and publication
after losing or replacing the runner lock following BTC. A manual halt
could also follow a veto. The observer now checks the original locks before
opening the store lock. The corrected cases withhold publication and
preserve the missing or substituted evidence. A manual attempt after
a veto is rejected. These are offline fixtures. A fresh independent
review and the real host gates still apply.

At `302816d` full Linux race, vet, build and 15 disposable manager
scenarios passed. Independent review found that a standalone switch
could mistake a lost used file for an unclaimed campaign or recreate
missing pre-start state. Negative fixtures reproduced these failures.
The pre-start switch now checks a positive sealed permit, initialized
control, unchanged account and equity, both locks and the owner veto.
The watch and standalone switch share one irreversible attempt path.
Neither action may use missing evidence as authorization. Re-review
confirmed the lock correction and exposed a stale pre-start control.
The permit now binds the original UTC window. The standalone switch
rejects a control dated before the start or at or after the exclusive
end, without requiring current approval to perform a safety stop.

At `f710b42` full Linux race, vet, build and 21 isolated manager
checks passed. Further review found that an account contradiction after
UTC midnight could leave a mismatched session date or overwrite damaged
timestamps. All three regressions reproduced. The observer now validates
the journal and original control under the paper lock before recording
the contradiction. It updates the session and timestamp together and
keeps account reconciliation pending. Invalid control remains untouched.
The 23:55 to 00:00 rollback and two damaged timestamp cases passed among
162 focused observer cases and subtests with no skips. Changed-line lint
passed. Independent review and exact release gates still apply.

## Historical observer v1 changed files

| Paths | Change |
| --- | --- |
| `pkg/ai/crypto_shadow_approval_linux.go` and `crypto_shadow_release_linux.go` | Separate wire type, fixed version, clock, file trust and artifact pins |
| `pkg/ai/crypto_shadow_linux.go`, `crypto_shadow_state_linux.go` and `crypto_observer_ledger_linux.go` | Explicit exposure receipts, reservation veto and zero-activity admission without settlement |
| `pkg/ai/crypto_budget.go` | Clarify two replay comments. No change to aggregate checks or settlement logic. |
| `pkg/ai/crypto_observer_linux_test.go`, `crypto_shadow_linux_test.go` and `crypto_shadow_restart_linux_test.go` | Approval, isolation, contamination, restart and stop regressions |
| `deploy/crypto-shadow-operations.md` and `docs/specs/FLEET-460.md` | Operator procedure, release evidence and verification |

The #291 change left the static units, broker, spending code and Stage 1 files unchanged.
The following earlier history describes the original readiness release.

## Original readiness files

| Paths | Change |
| --- | --- |
| `cmd/gelt-crypto-shadow/main_linux.go` | Fixed Linux entry point |
| `pkg/ai/crypto_shadow_linux.go`, `crypto_shadow_approval_linux.go`, `crypto_shadow_state_linux.go` | Command, reviewed scope, persistent admission and receipts |
| `pkg/ai/crypto_budget.go`, `crypto_runner.go` | Shared budget, validation and latch helpers with the sealed replay |
| `pkg/broker/alpaca_paper_account.go`, `alpaca_crypto_shadow.go` | Bounded paper account and empty-exposure reads, per-request approval |
| `pkg/ai/crypto_shadow_linux_test.go`, `crypto_shadow_restart_linux_test.go`, `pkg/broker/alpaca_crypto_shadow_test.go` | Fake transports, disposable command tests and independent process races |
| `deploy/gelt-crypto-shadow.service`, `deploy/gelt-crypto-shadow.timer`, `deploy/crypto-shadow-operations.md` | Static supervisor and owner procedure |
| `docs/specs/FLEET-460.md` | Scope, constraints and verification |

## Offline verification

From the checkout root on Linux with private disk scratch, Go 1.26.12,
offline modules, an empty credential environment and isolated networking,
run the following serially. Only the existing TLS fixture uses loopback.

```sh
packages='./cmd/gelt-crypto-shadow ./pkg/ai ./pkg/broker ./pkg/shadow'
cases='^Test(CryptoShadow|CryptoRunner|BudgetStoreExportsOnlyClose|AIBudgetSameMonthRecovery|AIBudgetRestartConsistency|MarketSpotEvidence|MarketReceiptsAreIndependentSnapshots|PaperRunnerControl|WithPaperRunnerLockSerializesStores|PaperAccountReader|PaperPositionReader|MarketCrypto|MarketBars|MarketPagesCancellation|MarketReceiptAtBodyCompletion)'
go test -race -p 2 -parallel 1 -count=1 -run "$cases" $packages
go vet -p 2 $packages
CGO_ENABLED=0 go build -p 2 -trimpath -buildvcs=true -o "$OUT/gelt-crypto-shadow" ./cmd/gelt-crypto-shadow
git diff --check d6fd8e3ba60f95531cd155440ccbc3bed6ff9d3f HEAD
```

At implementation commit `0c65f296a088699ac94c4f9757d3447703e16a59`,
293 focused race cases and subtests passed, with no skips. Focused vet,
changed-line golangci-lint, build, diff checks and offline
`systemd-analyze verify` against a disposable root passed. The ordinary
binary refused missing approval, preparation without approval and invalid
mode. A separate private build-time overlay replaced only clock and HTTP
transport for end-to-end rehearsal. It validated 1,440 simulated GETs,
288 consecutive paired slots crossing UTC midnight, duplicate starts,
restart, the durable stop and ledger integrity. Tracing each command and
its descendants showed no network syscalls. No reservations or dispatches
were created by the rehearsal. This simulated day was accelerated.
The overlay cannot be used for deployment.

The local scope is focused. Full repository race, vet, build, vulnerability
and required CI checks belong to the coordinated delivery gates. No
credential access, real ledger operation, broker or provider request,
order, service activation, paid dispatch or deployment was performed.

## Review and correction evidence

Each revision below received independent functional and adversarial
review of the complete change and the delta. New regression tests first
reproduced the reported failures in disposable state.

* On `01d9abf` the reviewers found two high-severity issues. Approval
  could expire between GETs, and an orders or positions outage could hide
  an account contradiction. Revision `2a7434e` checks authority before
  each request, bounds the read context by expiry and checks the baseline
  before any later reads. Both reviewers confirmed the fixes. The change
  also checks the latest receipt hash and limits the rollback wait.
  With the lock held the halt timed out after 10 seconds with exit 124 and
  no false success. The ordinary binary retained a successful halt across
  restarts. Both credential permission layouts passed with synthetic files.
* The next reviews found that a non-USD account could be treated as a
  transient outage and that approval could change during preparation.
  Revision `095fe08` persists the currency contradiction and leaves partial
  state quarantined on an expired, withdrawn or changed approval.
* The next tests reproduced a crash before the lockout write, loss of
  prior spend despite a surviving receipt and a clock reversal inside one
  slot. Revision `babd76e` commits a pending account check before the GETs.
  A competing process and a cold restart both refused the interrupted
  check. An ordinary transient failure allowed the next slot. This change
  also checks the last gross receipt and tracks UTC through admission.
* Tests on `babd76e` then exposed lost spend during a first collection or
  after duplicate recovery, and a broker clock reversal between request
  start and the GET guard. Revision `10298840dfdf609c97b414bab0d6a0715e0e1aec`
  records spend in the settlement transaction and shares the checked clock
  through transport and body receipt. Tests also reject a missing or
  replaced trigger and deny a GET on reversed UTC.
* On `1029884` the reviewers confirmed both fixes. Tests then reproduced
  a successful duplicate after an unresolved hold vanished or approval
  expired during recovery. Revision
  `485f34c189faf8768b1a900fc19352a410edfb28` counts reservations at
  insertion and checks approval and time again on duplicates. A cold
  process refused a missing hold even after the reserved total was reset.
  Additional tests reject an altered reservation trigger or spend floor.
* Both reviewers of `485f34c` confirmed the lost-hold and expiry fixes.
  They found that a cold process could acknowledge a duplicate before
  the receipt’s admission time. The test reproduces collection at 25
  seconds past the slot, admission at 35 seconds and a restart at 30.
  Revision `c5de5e6eaed14eada7e29212c399f98199a435a9` rejects the
  early restart with zero reads and permits duplicate acknowledgement
  when the clock reaches the admission time.

Five diagnostic traces showed an unidentified detached thread. These
were two combined traces on `095fe08`, one on `babd76e`, and per-thread
and summary attempts on `485f34c`. All five remain inconclusive.
Per-thread traces of the ordinary refusal and the entire simulated day
on `1029884` showed no network calls.

On `485f34c`, the same detached-thread message appeared even with
`strace -f -e trace=none -e signal=none`, which selects no syscalls for
display. Socket and io_uring syscalls were prohibited in the tracer and
its descendants. That control completed all 288 slots. This reproduces
the diagnostic without identifying the earlier detached threads.

The independent enforcement check uses a private network namespace and
a kernel filter that kills any process attempting a socket or io_uring
syscall. Its local socket-pair control died with SIGSYS. The ordinary
refusal and the full simulation passed under this filter. The simulated
run verified 288 paired slots, 1,440 simulated GETs, suppression of
duplicate starts, database integrity, a persistent halt and zero
reservations or dispatches.

Both reviewers of `c5de5e6` found no remaining issue. All 322 focused
race-enabled cases and subtests passed without skips. Focused vet,
changed-line lint, Linux build, static unit verification, shell syntax,
relative documentation links and diff checks passed. The UTC calendar
check produced 23:55:30, 00:00:30 and 00:05:30 across midnight. The
kernel-filtered rehearsal passed on that exact revision.

The final review and CI receipts belong with the exact PR head. The
designated Astra review, merged-source build, private release evidence
and genuine owner-authorized paper soak are separate acceptance gates.

## Designated review follow-up

Astra held `38c493af657fadeea5e94967801a41e7982f3761` because missing
buying power could hide an explicit currency conflict and the runbook
listed a stale activation prerequisite. In the offline command rehearsal
an otherwise matching EUR response left the earlier build free to record
an observation after five simulated reads on a healthy restart.

Revision `4513f4dccc92832e9e0b13ec12970065f45ef626` checks each explicit
baseline field independently after rejecting structurally ambiguous JSON.
A cold process with a healthy USD fixture made zero reads and recorded
zero observations after the EUR conflict. Both the pending check and
reconciliation lockout survived. The equally incomplete USD control
withheld one slot and permitted the next healthy slot with five simulated
GETs and one observation. The ordinary outage recovery test also passed.
The options reader still requires complete USD evidence and options
approval. The runbook and this specification now follow the owner-approved
FLEET-467 dependency order.

Both local remediation reviewers found the two issues addressed on
`4513f4d`. The 343 focused race cases and subtests passed without skips,
as did scoped vet, changed-line lint, Linux build, static unit validation
and the kernel-filtered 288-slot simulation. All command fixtures used
disposable state and fake transport. Astra cleared the corrected head
`cd380a8` and
[PR CI](https://github.com/Zkrausman/Gelt/actions/runs/50127878466) passed before merge.

## Prior documentation verification for the unversioned observer

Only `deploy/crypto-shadow-operations.md` and `docs/specs/FLEET-460.md`
change. The runtime source passed [merged CI](https://github.com/Zkrausman/Gelt/actions/runs/50132101793).
The clean Go 1.26.12 Linux amd64 rebuild matched all 16,816,404 staged
bytes. The static ELF, Go build metadata, import graph, linked functions,
disassembly and source agreed on the three fixed actions. The shared
notification package starts a worker but the program contains neither
queue producer. Ledger recovery remains linked. Reservation creation,
model dispatch and order methods have no reachable entry. Units and
runtime inputs are unchanged.

All 343 focused race cases and subtests passed. The full Linux race
suite, vet, build and disposable-root unit verification also passed.
A private loopback-only TLS fixture exercised the exact unmodified
executable with synthetic credentials and state.
The fixture checked hosts, methods, paths, queries and credential scope.
Process traces matched the five expected connections for a new paired
observation. A cold duplicate made none. The approval binding and halt
survived restart. The seven budget tables and both budget counters
retained their prepared values throughout the successful case.
The same binary committed two synthetic slots 300 seconds apart across
cold processes with ten GETs and unchanged budget state. The runbook
queries passed after preparation, observation, duplicate and halt.
A synthetic 24-hour record passed. Twenty invalid variants failed before
initialization, including each false flag, bad digest, nonpositive room,
wrong month, future start and expiry. A hold, a pause, pending account
reconciliation or missing credentials blocked before
network access. Redirect, outage, a currency conflict, a position,
stale data, access denial and extra pagination yielded no paired row.
The ETH second-page case stopped at six GETs.

These are offline checks. Private operator access, actual setup, monitored
restart, the 288 scheduled pairs and final stop remain operational evidence.
This change grants no new permission to install or start anything.

The first documentation review flagged a rollback that could invoke the
binary after losing trust in its bytes or path. The corrected procedure
skips that latch, requires the separate two-unit stop and escalates an
unconfirmed halt. Review also clarified the exact USD equity string and
the independent evidence required for all callers sharing the cap.

Fresh functional and adversarial review of the correction at
`b5c4c9a` found no blocker or high-severity issue. Isolated command
fixtures verified both-unit stop attempts after a skipped latch,
changed executable or latch timeout. They also exposed a failed stop
in the receipt. No real privilege or service operation was involved.
Final independent review and CI apply to the complete documentation head.

## Observer v1 verification

On base `d6fd8e3ba60f95531cd155440ccbc3bed6ff9d3f` the new regressions
reproduced acceptance of an unversioned file and settlement before a
duplicate response. Candidate `f641508` rejected both. All 363 focused
race cases and subtests passed without skips. The full Linux race suite,
vet, build, changed-line lint and disposable-root unit verification passed.

The clean candidate binary ran unmodified against loopback-only TLS
fixtures and disposable state. It rejected the old authority, 29 invalid
records and nine file checks before initialization. A changed service,
timer or schema blocked a prepared ledger before any GET. A clean paired
slot required five GETs. An extra ETH page stopped at six without a row.
The budget tables and monotone counters stayed unchanged. A duplicate
made no request, a changed proof blocked and both halt latches persisted.
Static inspection found no linked model reservation, settlement, dispatch
or order submission method. The separately staged preflight accepted
the matching fixture and refused missing pins, a wrong revision, a
wrong binary digest and a modified timer. Inert command fixtures exercised
the two-unit stop even with a missing pin, failed latch or changed binary.

This is offline evidence. A merged executable has a distinct revision
and digest. Require independent release verification, operator control
and real supervised evidence before any operational acceptance.

### Observer v1 review corrections

On `26d5c13` both reviewers found that the per-request check could wait
on the process and SQLite locks after validating the release. A regression
with a real writer lock and a synthetic account confirmed a read after
withdrawal. A second simulated a slot going stale during hash verification
and saw an extra ETH read. The guard now reopens the owner record and
rechecks the running file, units and control under both locks, then
samples UTC again for expiry, deadline and freshness. The locks are
released before transport. Clearing a pending account check also verifies
the approval inside the writer transaction. Both regressions and the
release-change control passed five consecutive race-enabled runs.

The corrected implementation at `fc51b22` passed 365 focused race
cases and subtests without skips, full Linux race, vet, build and
changed-line lint. The original unmodified candidate recorded two
synthetic slots 300 seconds apart in cold processes. The corrected
CLI passed the isolated five-GET observation, extra-page rejection,
artifact and approval refusals, budget checks, restart and persistent
stop tests. Both AI command-line tools rejected an observer approval
argument without a network call. The separate private operator handoff
now requires a successful positive UID lookup. Ten isolated management
fixtures exercised missing identity, attached overrides, untrusted
time and unavailable rollback. No real service or privilege command ran.

Fresh functional and adversarial review of the correction and private
handoff found no blocker or high-severity issue. The full documentation
head requires its own independent review and CI before merge.
