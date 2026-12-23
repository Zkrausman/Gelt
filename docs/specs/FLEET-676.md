---
ticket: FLEET-676
status: template-only
tier3_locked: true
route: ROUTE_SHADOW_ONLY
---

# Weekday Macro-6 ETF shadow templates

## Scope

- `ops/fleet/systemd/gelt-shadow-etf.service` runs the existing collector
  and offline simulator in order under the user manager.
- `ops/fleet/systemd/gelt-shadow-etf.timer` schedules 22:05 UTC on weekdays
  without catch-up. This includes exchange holidays. The collector owns
  session eligibility.
- `ops/fleet/healthcheck.py` pins both files in the eight-unit inventory
  and adds the separate read-only `--etf-forward PATH` mode.
- `ops/fleet/test_fleet_ops.sh` and `ops/fleet/test_healthcheck_edges.py`
  exercise the templates and health CLI. This spec records their contract.

## Handoff

The service uses an empty environment and isolated /usr/bin/python3.
Home-relative specifiers expand into separate arguments. The wrapper never
reads the env file. Only the collector receives its path. The collector
writes one compact JSON line with a lowercase 64-hex sha256 followed by
the integer sessions count. Capture that line privately, discard collector
stderr, and require success and at least 120 sessions. A failed collection
or malformed receipt exits before replay. Only that digest selects the
snapshot. The simulator receives no credential argument and publishes
etf.forward.json in the separate forward directory. Its exit status
becomes the service status. Both directories use 0700.

The health CLI uses the existing plain and bounded checks, refuses the
Paper directory, and reads at most 512 KiB from one regular single-link
file. Require the v1 ETF schema, literal true lock, shadow-only route and
nonempty books with positive equity and spy_equity. Parse JSON integers
and plain decimals exactly. Only reduced recurring ratios use quoted
fraction syntax. The check does not attest freshness, performance or
eligibility for allocation. Existing shadow-root checks remain unchanged.

## Offline evidence

- `bash ops/fleet/test_fleet_ops.sh` passed under the shared lock with
  offline Go module resolution. The test uses a disposable root for
  systemd-analyze verify and a synthetic executable for the ETF handoff.
  It exercises failure propagation, malformed and duplicate receipts,
  path boundaries and suppressed diagnostics.
- `python3 -m unittest ops/fleet/test_healthcheck_edges.py` passed 13 tests,
  including 15000000/68701 and 201825/824, a long decimal, signed non-equity
  fields, invalid locks,
  links, bad fractions and template mutations.

No installation, activation, actual credentials, market data, account or
order actions. No change to the 0.000207247 BTC reserve or spending gates.
