---
ticket: FLEET-886
issue: 777
base: af85cc2f2be272b8f4e5a152ae0ea67cab650dea
tier: 1
evidence: synthetic
calendar: NYSE-2025-2027-v1
tier3_locked: true
options_live_unlock_usd: "2500.00"
activation: false
route: ROUTE_SHADOW_ONLY
status: NOT_QUALIFIED
holdout_accessed: false
---

# Options session freshness and coverage

Use this diagnostic on invented SPY, QQQ and IBIT fixtures. It distinguishes
a missing latest session from gaps earlier in the window. It counts observed
quotes, including zero bids. Coverage gives no evidence of executable fills,
verified contract terms or eligibility to trade.

## Reproduce a holiday-weekend audit

From the repository root, create two disposable chains. The reader itself
only writes to stdout. These examples skip July 2 to show a fresh but
incomplete window.

```sh
dir=$(mktemp -d)
python3 -B -c 'from research.datalake.test_options_session_audit import chain, snapshot
from pathlib import Path
import sys
for day in ("2025-07-01", "2025-07-03"):
    snapshot(Path(sys.argv[1]), chain(day), day)' "$dir"
python3 -IS research/datalake/options_session_audit.py --snapshot-dir "$dir" \
  --start-date 2025-07-01 --as-of-utc 2025-07-06T12:00:00Z
python3 -IS research/datalake/options_session_audit.py --snapshot-dir "$dir" \
  --start-date 2025-07-01 --as-of-utc 2025-07-06T12:00:00Z --format markdown
```

The example requires July 3 at 17:00 UTC, the early close before Independence
Day. Each root has 12 distinct quotes and two zero bids for a ratio of
`1/6`. All three DTE buckets lack July 2. Rewriting the files or changing
their modification times cannot change the required session or coverage.

## Input contract

- `--snapshot-dir` selects a private, dedicated 0700 directory containing
  only single-link 0600 `<sha256>.json` collector fixtures. The reader
  checks ownership, content digests, path components and file identities.
  It accepts up to 256 captures, 8 MiB each, 128 MiB total. An empty
  directory reports all expected sessions missing. Use an isolated
  fixture directory outside host state, data lakes and sealed history.
- `--start-date` is an inclusive ISO calendar date. `--as-of-utc` supplies
  the decision clock in canonical UTC RFC3339Nano with a final Z. The
  end of the window is the latest NYSE session whose close is at or
  before this clock. Start must be no later than that session.
- Optional `--observed-at-file` points to a separate private
  `observed-at.txt` of at most 32 KiB, in the [collector clock
  format](FLEET-710.md). Supply exactly one
  `<sha256>.json=<UTC RFC3339Nano>` line per capture. Capture date,
  filename and clock must match. Distinct files sharing a capture instant
  are reported together. An observation after the decision clock fails.
- `--format` selects canonical sorted compact `json` with a final LF
  (default) or `markdown`. Gaps and staleness are valid reports. Bad
  inputs exit nonzero without a partial report. The CLI never calls a
  provider, discovers a host directory or reads credentials.

Use the compact [collector format](FLEET-753.md) in the exact field order
shown, with no trailing LF. Each file contains 2–15,064 strictly ascending
unique compact OCC symbols for the three supported roots. Prices are
nonnegative strings with at most 16 integer and 16 fractional digits.
Invalid dates, crossed prices, future quotes, duplicate fields, malformed
JSON, altered hashes, links and conflicting prices for a repeated in-scope
contract timestamp fail the audit.

```json
{"utc_date":"2025-07-03","feed":"indicative","quotes":[{"symbol":"QQQ250717C00100000","bid":"1","ask":"1.25","timestamp":"2025-07-03T15:00:00Z"},{"symbol":"SPY250717C00100000","bid":"0","ask":"1.25","timestamp":"2025-07-03T15:00:00Z"}]}
```

## Session and quote rules

Use the repository's pinned NYSE-2025-2027-v1 holidays, including
January 9, 2025, and early closes from `internal/etfshadow/calendar.go`.
Convert 09:30–16:00 Eastern, or 09:30–13:00 on short days, to UTC with
the pinned US daylight-saving transitions. Both endpoints are inclusive.
Before today's close the previous completed session is due. Weekends and
closed days never contribute gaps. The January 1–2, 2028 weekend still
uses Friday, December 31, 2027. Reject a lookup that reaches a weekday
outside the pinned calendar. This is a session-close diagnostic, independent
of the scheduled options audit publication deadline.

A quote must fall on its declared capture day during session hours.
The optional observation must also fall in that session, with the quote
at or before observation and no more than 900 seconds old, including
nanosecond precision. Without that file, `quote_only` uses the quote's
own timestamp. Capture age and duplicate capture instants are unknown in
this mode. No filesystem timestamp supplies timing evidence.

Compute UTC calendar DTE from the OCC expiry and capture date. Collector
rows must have 1–45 DTE. Watched 1–13 DTE contracts cannot fill a gap.
For 14–45 DTE, count each distinct (OCC symbol, quote timestamp) once.
Two contracts can share a clock. Repeats for one contract increment
`duplicate_timestamps` without inflating counts or ratios.

## Output and verification

The JSON schema is `gelt.options.session.audit.v1`. Both formats retain
`tier3_locked: true`, `options_live_unlock_usd: "2500.00"`,
`activation: false`, `ROUTE_SHADOW_ONLY` and `NOT_QUALIFIED`.

- `required_session`, `required_close_utc` and `expected_sessions` define
  the window. `fresh` requires at least one in-band observation per root
  on the required session. `complete` requires every bucket for every
  root on every expected session.
- `roots` contains per-root totals and inclusive `buckets` of `14-21`,
  `22-35` and `36-45`. Each reports `latest_session`, `fresh`,
  `covered_sessions`, sorted `missing_sessions`, distinct `quotes`,
  `duplicate_timestamps`, `zero_bids` and `zero_bid_ratio`. The ratio is
  an exact reduced string or null when no observation qualifies.
- `captures` counts input files. `clock` distinguishes `observed_at`
  from `quote_only`. `duplicate_capture_timestamps` lists observation
  ties. `excluded` counts rows outside the window, outside session hours,
  stale or below 14 DTE.

Only `research/datalake/options_session_audit.py`,
`research/datalake/test_options_session_audit.py` and this spec change.
The 16 synthetic tests passed, including rewritten stale captures,
Christmas weekend, summer and winter early closes and the 900-second
boundary. The draft PR records the committed diff checks.

```sh
python3 -m unittest research/datalake/test_options_session_audit.py
python3 scripts/diff_guard.py "$(git merge-base origin/master HEAD)" HEAD
git diff --check "$(git merge-base origin/master HEAD)" HEAD
```
