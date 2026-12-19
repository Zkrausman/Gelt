---
type: Specification
title: FLEET-467 headless BTC observation and offline liability fixtures
status: offline-candidate
execution_enabled: false
---

# Synthetic readiness evidence

This command is isolated from the attended observer and all production
adapters. No credentials, endpoint, supplied files, network, account or
clock inputs are accepted. Run from the checkout root with cached modules.

```sh
GOPROXY=off go run ./cmd/gelt-brk-fixture above
GOPROXY=off go test -race -count=1 ./cmd/gelt-brk-fixture
```

## Daily inputs

In `cmd/gelt-brk-fixture`, `main.go` supplies deterministic synthetic pages,
`daily.go` qualifies the injected typed evidence and `daily_test.go` tests
rejection and restart. The input contract follows local replay 97da397b
and [FLEET-480](FLEET-480.md). The synthetic venue label is Kraken native
spot, BTC/USD, 1Day. No real location or feed binding was found. Only
literal synthetic location and feed labels qualify. There is no operational
mode or proof of source authenticity, entitlement, first availability,
finality, timing policy or native historical data.

Two separate requests cover the 150 consecutive prior UTC midnight ends
and the designated midnight. Bars require positive exact decimal closes,
explicit finality, revision, matching identity and in-order page and session
evidence. The requested range excludes older history. Extra rows, conflicting
revisions and intraday replacements invalidate the window. Each page binds
the previous page digest and continuation. Observation is the synthetic page
receipt. Validation determines known-at time. The entire seed must be
validated by freeze, before the signal arrives. Collection rejects reversed
or discontinuous clocks, explicit suspension, different boot epochs and
over one second of wall versus boot divergence. The inherited synthetic
decision window is [close + 30s, close + 120s). No operational daily timing
contract is inferred. SQLite freezes the first evidence, including failures,
and binds the verdict to the stored body. Reopening never requalifies
a rejection, even when JSON normalizes an invalid timezone to UTC. The digest checks integrity within
an intact trusted fixture, not wholesale database replacement.

The synthetic cases `below`, `tie` and `above` compare 99.99, 100 and 100.01
against a maximum prior close of 100 despite highs of 200. Only the last
is LONG. `unfinished` yields NO_DECISION. `eth-outage` retains the BTC
comparison with missing ETH observation and confers no authority.
Local checks cover source, missing sessions, older 999, decimal precision,
pagination, late evidence, clock faults and correction after reopen.
Exact verification accompanies the candidate. No FLEET-467 launch,
order authority or change to any spending gate is implied.

### FLEET-487 strict decision cutoff

In `daily.go`, every page must finish validation strictly before the
synthetic decision cutoff D. Existing ordering requires receipt at or
before validation. Seed validation may still finish exactly at freeze,
which must precede signal receipt. This does not establish a real
provider window, finality or availability at any past cutoff.

In `daily_test.go`, the original reader returned LONG for a breakout
received or validated exactly at D. The focused regression accepts D
minus one nanosecond and requires NO_DECISION at D and later. It checks
that an equality rejection survives reopening and refuses a replacement
for the same session, and that validation exactly at seed freeze remains
eligible. Verification is synthetic only.

## Fake-only lifecycle

```sh
GOPROXY=off go run ./cmd/gelt-brk-fixture lifecycle
```

The single synthetic LONG scenario in `scenario.go` runs in a fresh private
temporary SQLite directory. It closes and reopens the database after fake
acceptance, then removes the fixture on normal return. There is no input
path, account selection, broker or model client. A second CLI invocation
creates an independent simulation. It cannot resume a real campaign.

- `daily.go` carries the decision clock into the replay. `main.go` selects
  the closed scenario list and opens SQLite with full synchronization and
  immediate writer transactions. `journal.go` replays immutable events and
  checks their chain and head before updating. A separate fake order row
  models durable acceptance after the single dispatch event. Recovery queries
  the original ID outside the journal transaction. A lost writer connection
  loses its temporary dispatch grant. A cold reader cannot reconstruct it.
- `lifecycle.go` uses the local 97da397b client ID convention, exact paper
  origin, synthetic flat starting position and fixed ten-unit BTC buy GTC.
  The account, strategy, session, daily digest, payload hash, worker version,
  order quantity and conservative model hold precede simulated dispatch.
  Missing ETH, an invalid decision or CASH cannot reserve. Stop, recovery,
  clock reversal and expiry fence further dispatch without canceling GTC.
  The fixture never sends a cancellation request or polls a real order.
- Complete synthetic order, execution and position evidence must agree.
  Duplicate execution IDs count once, conflicting or lost fills fail, and
  cancellation acknowledgement alone releases nothing. With four filled,
  Stop leaves six pending. A late fill of two units leaves four pending.
  Terminal cancellation releases exactly four, with six still executed.
- The separate model ledger uses integer micro-USD rounded up from
  nano-USD. Complete synthetic scope and UTC month, known outside liability,
  lag coverage, exclusive writers and no other pending liability are required
  both at reservation and dispatch. As in FLEET-480 an exact fit qualifies.
  No additional headroom remains at 90,000,000 local or 100,000,000 gross.
  No provider limit supplies missing evidence. Missing usage retains the
  hold across restart or month changes. Only a trusted final usage fixture
  matching request, payload and month settles once. Excess latches overrun.
  The example settles 250,001 micro-USD after broker reconciliation.

`lifecycle_test.go` and `crash_test.go` cover terminal and ambiguous states,
contradictions, competing writers at the final microdollar, corrupt history,
month transitions, exact limit boundaries, two recovery connections and
child exit before and after reservation, dispatch, acceptance and settlement.
The journal assumes an intact private directory and cooperating writers.
A digest cannot authenticate external facts or detect wholesale rollback.
Scope-wide liability, broker authority and execution completeness are
synthetic assertions. No operational restart, real accounting, account
safety, live feed or cost enforcement is proved. All other paths remain
unchanged and Tier 3 remains locked.

### Release and restart checks

The frozen session key and date are unique. An invalid input consumes the
decision through a minimal rejection record even when the input cannot be
serialized. A cold corrected attempt cannot replace it.

The fake broker validates its next snapshot against its own durable row
and the imported history. The journal independently compares the complete
snapshot with that row under its writer lock before any release. Lost
acknowledgement cannot erase an execution or lower its cumulative total.
A terminal history requires consistent broker proof when reopened.

`scope_test.go` uses separate frozen UTC daily decisions, each with a
different client ID, in one database. Each admission checks all session
histories under the same writer transaction. An unresolved January model
hold blocks February even after terminal order reconciliation. Settling
the January hold permits the identical February request. Two otherwise
eligible distinct January intents contend for the last microdollar. One
wins. Previously settled amounts within the UTC month still count after
release. The supplied prior amount excludes settlements in these fixture
histories. This synthetic store has no authority over other programs.

A terminal order with any executed BTC still blocks both reservation and
dispatch in every subsequent session, including across UTC months.
Settled model cost and canceled remainder do not prove a flat position.
No liquidation or flattening override exists. The cold restart regression
in `scope_test.go` retains four filled units, releases six, settles model
usage and refuses a distinct next-day buy before any new journal event.
Its zero-fill control admits the next reservation.

## Headless BRK150 observation on Linux

The separate opt-in `gelt-attended --headless-brk150` path runs one
24-hour, public-data-only session. No browser, port, controlling terminal,
broker credential, model client or inference is involved. LONG and CASH
are logged observations only. The command has no account, submit, cancel
or restart authority. It cannot establish paper lifecycle readiness.
No flag supplies a custom endpoint, state directory or credential.

### Operator procedure after exact review, CI and launch authorization

Build `go build -o gelt-attended ./cmd/gelt-attended` from the approved
clean checkout. Verify the release and absolute binary path. Use the
non-root owner's systemd user manager with an existing persistent home.
The following is an operator example for a separately approved start.
The clock starts at successful one-use claim. There is no scheduled job.

```sh
systemd-run --user --unit=gelt-brk150 --property=Restart=no --property=TimeoutStopSec=8s --property=RuntimeMaxSec=86415s /usr/bin/env -i "$PWD/gelt-attended" --headless-brk150
journalctl --user -u gelt-brk150 -o cat
systemctl --user stop gelt-brk150
```

The last line is manual Stop. SIGTERM, SIGINT and SIGHUP stop the run.
Use a private journal and check the final JSON result. Only the application's
`expired` event with a successful exit confirms normal expiry. The supervisor
timeout is a drain backstop. A killed process, lost user manager or missing
summary leaves the outcome unconfirmed. Disconnecting a terminal does not
stop a user service. Full logout may stop the user manager unless it already
survives logout. Reboot ends this transient run. Neither automatically
restarts this process. Do not enable linger or change service policy as
part of this procedure.

The command permanently consumes `.gelt-fleet-467-headless-1-used` in the
OS owner home before reads. Concurrent and later invocations fail closed.
Never delete or relocate the marker. Existing attended markers and paper
state are separate. Do not run the command for a credential check.

### Evidence and limits

For a Sunday 2026-12-20 17:00 UTC start, the first prospective daily
close ends Monday 2026-12-21 00:00 UTC. The observer checks completed
BTC/USD and ETH/USD five-minute pairs, normally from slot +30s. It freezes
150 immediately preceding completed BTC/USD UTC day closes before that
midnight. Seed gaps allow another seed request on the next scheduled
pair. Only the midnight slot can request that day's signal after close.
Signal validation must finish strictly before +120s and within the existing
25s collection budget. No late replacement, resampling or gap filling.
A missing pair or failed daily read logs a gap and skips the slot. ETH is
observation-only. An expired, stopped or unhealthy session cannot commit
new evidence. The 24-hour limit uses both UTC and boot elapsed time.

The public Alpaca US crypto bars route uses native 1Day requests with
ascending, contiguous UTC starts, an exclusive end and bounded pagination.
Only the requested BTC closes enter the comparison. The logged evidence
includes page completion times, final local validation time, a digest of
the typed window, the seed maximum and the signal close. Only a strict
breakout gives LONG. The daily contract is prospective and assumes
completed UTC intervals. It does not prove provider finality, later
revision behavior or that a historical price was known earlier.

The old uncertain FLEET-488 intent remains a separate blocker for **all**
order admission on its account. Neither a different key, an empty account
snapshot nor a read-only session clears that hold. Independently reconcile
the original client ID, order, executions, fees, cash, positions and open
orders under the reviewed paper procedure before considering admission.
Do not route signals into the one-shot tool. A future reviewed broker
adapter must bind only https://paper-api.alpaca.markets, authenticate the
approved paper account and serialize durable reservations and duplicate
checks with Stop and expiry. Its existing owner-only input must be read
as bounded inert literals for APCA_API_KEY_ID and APCA_API_SECRET_KEY
only, rejecting duplicate or missing fields, links and unsafe permissions.
Never source it, discover alternate credentials, log values or accept a
URL override. This command never opens that file.

### Implementation and offline verification

- `cmd/gelt-attended/main_linux.go`, `session_linux.go` and
  `headless_linux.go` reuse the one-use claim, worker, gap accounting,
  time checks and bounded supervisor drain.
- `pkg/broker/alpaca_btc_daily.go` reuses guarded anonymous GETs and
  the pagination and full-body timing in `alpaca_market_observation.go`.
  Earlier readers retain their exact envelope rules.
- `internal/brk150/close.go` shares exact rational comparison with
  `cmd/gelt-brk-fixture/daily.go`. No synthetic feed becomes operational.
- `headless_linux_test.go` and `alpaca_btc_daily_test.go` exercise
  scheduled restart refusal, gap recovery, strict ties, cutoff, Stop
  during collection, a simulated full day, pagination and invalid data.
  Run `go test -p 2 -race ./cmd/gelt-attended ./cmd/gelt-brk-fixture ./pkg/broker`.
  A compiled CLI check without a terminal in a disposable home and isolated
  network namespace verified concurrent refusal, Stop exit 0, restart and
  extra-argument refusal. No real feed, logout, reboot, paper interaction
  or systemd activation was tested.

### Headless five-minute envelope correction

The original headless pair path rejected extra top-level metadata on
both symbols. Only headless observation now uses the tolerant envelope
for five-minute reads. The required bars, exact pair identity, OHLCV,
timing and pagination checks remain in force. The attended UI and older
readers still use the exact envelope. The broker regression reproduced
the original failure. A separate offline transport injection through the
headless scheduler produced one gap for an invalid close, both pairs on
the next two slots with extra metadata, a 150-close seed and a CASH tie.
