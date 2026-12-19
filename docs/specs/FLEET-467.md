---
type: Specification
title: FLEET-467 offline BTC daily and liability fixtures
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
