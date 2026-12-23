---
ticket: FLEET-688
status: DRAFT
scope: read-only local readiness
evidence: synthetic
tier3_locked: true
route: ROUTE_SHADOW_ONLY
---

# Three-clock shadow readiness

`python3 -IS ops/fleet/healthcheck.py --all-clocks <shadow-root>` checks
one local projection of the crypto, ETF and options clocks. Add
`--env-file <path>` to override the metadata path or `--min-free-bytes N`
to change the existing free-space check. The new mode is exclusive.
The four existing modes retain their CLI and JSON contracts.

The command emits a single sorted JSON object. For example, before the
first ETF publication the result can be

```json
{"checks": {"books_conserved": true, "cobalt_inputs": true, "disk_ok": true, "env_permissions": true, "etf_forward": false, "options_snapshots": true, "shadow_only": true}, "etf_status": "pending_first_tick", "healthy": false}
```

Exit 0 requires all seven checks. Exit 1 indicates missing or failed
evidence. Argument errors exit 2. A pending tick is distinct from a bad
ledger but cannot establish readiness. Absence alone cannot distinguish
an initial wait from a removed publication. The probe creates no state,
sends no requests and neither queries nor controls a running service.

## Evidence boundaries

* Crypto reuses the four daily projection checks and owner BTC floor.
  All clocks share one observation time in UTC.
* ETF reads `etf-forward/etf.forward.json` within the existing 512 KiB
  limit. Require the locked v1 schema, calendar and tape digest shape,
  six distinct combinations of $225/$450 and 5/10/15 bps, consistent
  targets and exact cash, fee, position and benchmark relationships.
  Flat equity must equal cash. For each held symbol all books must imply
  the same positive closing price. The summary omits the original tape,
  independent closing marks and full fill history. This check cannot
  authenticate that tape or independently reprice a single holding.
* ETF freshness uses the producer's `as_of` and the most recent scheduled
  Monday through Friday 22:05 UTC tick, including Friday across weekends.
  It can report `stale` while the scheduled job is publishing. Future
  timestamps and malformed ledgers are `invalid`. Only `current` passes.
* Options require at least one snapshot under `options-snapshots`. Verify
  every regular file against its lowercase SHA-256 JSON filename and
  require the indicative feed. Match the collector limits of 256 files,
  8 MiB each and 128 MiB total. The check confirms stored snapshot
  integrity and feed only. It makes no assertion about quote age,
  exchange holidays or whether both weekday collection times fired.
* The default `~/.config/gelt-shadow/marketdata.env` and any override use
  non-following stat calls only. Require a 0700 parent and a single-link
  0600 regular file with no symlink components. Exclude that file identity
  from clock reads even if a caller names it as a clock input. A symlinked file or parent
  prevents all clock reads because the target is unknown. A missing env
  file fails its own check and leaves the other checks available. No path,
  contents or credentials are included in the JSON.

## Implementation and verification

`ops/fleet/healthcheck.py` implements the mode, shared bounded reads and
status reporting. `ops/fleet/test_healthcheck_edges.py` covers the real
Python entry point with temporary roots, empty env files, mode changes,
path collisions, symlinks, malformed or oversized records, the snapshot
count boundary, ETF reconciliation, stale and future publications,
weekend rollover and crypto guard failures.

All 20 tests passed with `python3 -m unittest ops.fleet.test_healthcheck_edges`.
The isolated `bash ops/fleet/test_fleet_ops.sh` fixtures passed. Five
temporary synthetic ETF tapes with 120, 122, 126, 127 and 128 sessions
were processed through compiled `gelt-shadow-fleet -op simulate-etf-shadow`.
All five summaries returned `current` at their simulated observation times.
No operational files or services were examined. No live readiness claim
is made. See the draft PR for the exact source and hosted verification.
