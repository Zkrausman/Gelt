---
ticket: FLEET-672
base: 5fca71cc3b5d27c0301c2f9a85a9dd05542d3e5d
scope: synthetic offline options replay and inert user templates
tier3_locked: true
activation: false
---

# Indicative options snapshots

`internal/options/snapshot_adapter.go` accepts caller-provided bytes, SHA-256
basenames and UTC observation times. Supply one observation per chosen day
in increasing order, a root, its synthetic entry spot, cash, fee per leg and
close threshold of at least two days. The digest binds bytes only. The
collector supplies neither capture time nor underlying spot or size.

Require canonical collector JSON, sorted compact SPY, QQQ or IBIT symbols,
positive uncrossed quotes aged at most 15 minutes on that UTC day, and
14–45 calendar DTE throughout. An invalid row rejects the entire snapshot.
The first adjacent pair for the requested root accepted by Replay at entry
wins. Keep both exact contracts through the final explicit close, even if
another pair has better later coverage. Assume one contract available on
each side. Replay pays long ask less short bid and receives long bid less
short ask. It can close sooner at the configured threshold. Since collection
excludes contracts below 14 DTE, a two-day threshold alone cannot supply
an exit. No missing quote is synthesized.

`internal/options/snapshot_adapter_test.go` uses disposable synthetic files.
No allocation, qualification, order path or change to the $2,500 live lock
follows from a simulated fill.

`ops/fleet/systemd/gelt-options-snapshot.service` uses an empty environment,
direct argv and a fixed %h output path equivalent to the working directory
plus /options-snapshots. Only the existing collect-options GET operation
is selected. The owner retains all activation authority and separately
provisions a read-only market-data configuration at
`%h/.config/gelt-shadow/marketdata.env` (0600 in a 0700 directory).
The collector refuses the Paper directory. Its guard remains unchanged.
The offline unit test substitutes a disposable home and an empty file.
`ops/fleet/systemd/gelt-options-snapshot.timer` uses separate Monday–Friday
UTC entries. The combined expression 15:00,19:45 parses with seconds.
15:00 and 19:45 UTC mean 10:00 and 14:45 EST or 11:00 and 15:45 EDT.
Weekdays include holidays and early closes. Missed runs are not persistent.

## Offline evidence

`ops/fleet/test_fleet_ops.sh` checks the argument list and restrictions and
verifies syntax in a disposable root without executing the units.
The shell suite and all nine health-check tests passed. The only change
in `ops/fleet/healthcheck.py` adds the two exact SHA-256 pins. The template
directory now requires all six files, so a four-file copy fails validation.
The separate shadow-root check is unchanged. `ops/fleet/test_healthcheck_edges.py`
checks unexpected, missing and altered files in a temporary copy.

The focused Go 1.26.12 race run with -p 2 passed for internal/options and
test/archcheck. The graph had zero inversions, 46 of 55 packages reachable
and nine existing islands with none added. Focused lint reported zero
issues. These checks establish only offline fixture and template behavior.
