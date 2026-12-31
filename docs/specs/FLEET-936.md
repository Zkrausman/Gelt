---
ticket: FLEET-936
issue: https://github.com/Zkrausman/Gelt/issues/879
base: 4ed63aa5d968e1c26431c3d49ed17b67a8ccf371
scope: Tier 1 synthetic 2027 NYSE core-session and crypto calendar audit
tier3_locked: true
route: ROUTE_SHADOW_ONLY
holdout_accessed: false
---

# 2027 core sessions and continuous crypto receipts

Run the entire year with no arguments, or check one invented snapshot.

```sh
python3 -IS ops/fleet/nyse_2027_calendar_audit.py
python3 -IS ops/fleet/nyse_2027_calendar_audit.py 2027-11-25 closed closed 2027-11-25T00:00:00Z 2027-11-25T00:00:00Z
python3 -IS ops/fleet/nyse_2027_calendar_audit.py 2027-11-26T12:59:59-05:00 open open 2027-11-26T00:00:00Z 2027-11-26T00:00:00Z
```

Supply the snapshot, ETF and options core states, then BTC and ETH daily
receipts. A calendar date denotes noon in New York. An instant must include
seconds and Z or a known numeric offset, with at most six fractional digits.
The New York date must fall in 2027. Missing or inconsistent IANA zone data
fails closed. The audit checks both DST transitions before using the zone.

The [NYSE schedule](https://www.nyse.com/trade/hours-calendars) lists ten
full holidays and one shortened session on November 26. Both synthetic books
use the shared core interval from 09:30 ET inclusive until 16:00 ET exclusive
or 13:00 ET on November 26. Eligible options with later closes, including
13:15 ET on November 26, and extended hours are outside this contract.
July 2, December 23 and December 31 are regular sessions.

The JSON receipt separates the day's session type from each book's current
state and reports UTC bounds or null for a closed day. Following the fleet's
daily shadow convention, each crypto book must have exactly the current UTC
day's `T00:00:00Z` stamp, even on holidays and weekends. For example, at
20:00 ET on July 5 both receipts must already say July 6. This checks daily
continuity only. It cannot establish intraday quote freshness.

Invalid or mismatched inputs exit 1 without a receipt. All arguments are
literals. No paths, including those containing `sealed-holdout-`, are
accepted. The command uses no operating data, file times, wall clock,
network, credentials, orders or persistent state.

## Files and verification

- `ops/fleet/nyse_2027_calendar_audit.py` adds the isolated stdlib CLI.
- `ops/fleet/test_nyse_2027_calendar_audit.py` checks the schedule and refusals.
- `docs/specs/FLEET-936.md` records the contract and evidence.

The original `ops/fleet/holiday_boundary_check.py` stays unchanged.
The annual run passed 1,369 checks across 250 regular sessions, one early
close and 114 closed days. Nine tests passed under isolated discovery,
direct isolated execution and ordinary module loading. Coverage includes
every open and close to the microsecond, all ten first reopens, both DST
switches, stale receipts for each book on every date and invalid hour 24
with otherwise valid next-day receipts.

```sh
python3 -IS -m unittest discover -s ops/fleet -p test_nyse_2027_calendar_audit.py
python3 -IS ops/fleet/test_nyse_2027_calendar_audit.py
python3 -m unittest ops/fleet/test_nyse_2027_calendar_audit.py
python3 scripts/diff_guard.py "$(git merge-base origin/master HEAD)" HEAD
```

In the issue's direct unittest path invocation, `-I` excludes the checkout
from the import path and loading `ops` fails before discovery. The isolated
discovery command above supplies the start directory. The guard requires
both committed revisions and raises TypeError without them.
