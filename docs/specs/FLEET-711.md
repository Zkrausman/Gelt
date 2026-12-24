---
ticket: FLEET-711
title: Explicit Cobalt options inventory and offline operator checks
status: implemented
evidence: synthetic
tier3_locked: true
route: ROUTE_SHADOW_ONLY
base: 181f7d1b159e834f6c056ad3d847f09f40cb9372
---

## Template and health checks

`ops/fleet/systemd/gelt-shadow-cobalt.service` adds the FLEET-707 startup
opt-in `GELT_COBALT_OPTIONS_DIR=%h/.local/state/gelt-shadow/options-snapshots`
alongside the explicit ETF report after `/usr/bin/env -i`. The service keeps
its original hardening, read-only inputs, restart policy and loopback
address `127.0.0.1:8090`. The template supplies no credentials.

`ops/fleet/healthcheck.py` pins the complete service to SHA-256
`db997e208ddc7b378d5a12e748d7afa48d06d4c45f4a2b2a8dca3ace55554e41`.
All eight unit names and hashes must match. Template preflight checks
existing path components without following links. The collector may
create its directory on the first tick, so absence is permitted during
preflight. If present, the directory must belong to the effective user
and have exactly mode 0700. This check never scans captures.

`--all-clocks` requires the explicit shadow root to put the options
directory under the invoking user's absolute home. It rejects missing,
empty, traversing, linked and unsafe inventories. It opens the directory
without following a leaf link, checks its identity, reads relative to
that descriptor and rechecks the path before reporting success. The
existing environment-file exclusion, single-link file checks, digest
validation, indicative feed, 256-file cap and 8/128 MiB limits remain.
The seven checks and ETF status keep their original JSON shape.

`docs/runbooks/autonomous-fleet-ops.md` separates scheduled ticks, stored
inventory integrity, UTC date status and actual per-leg quote evidence.
It covers the December holiday schedule, selecting one verified capture
per session, the watch sidecar, and offline watch and bench commands.
The collector template and timers are unchanged. Publishing a watch
does not connect it to a collector.

## Verification

```bash
python3 -m unittest ops.fleet.test_healthcheck_edges -v && bash ops/fleet/test_fleet_ops.sh
```

- `ops/fleet/test_healthcheck_edges.py` passed 25 tests. The real CLI and
  temporary fixtures cover the private directory, permissions, home
  boundary, symlinks, directory replacement and protected input exclusion.
- `ops/fleet/test_fleet_ops.sh` passed under the shared test lock. It
  checked the two-variable environment using a substitute executable,
  verified unit syntax in an isolated root, and ran the compiled
  `sync-options-watch` and `replay-barbell500-bench` commands with invented
  inputs. The watch contained the two expected SPY legs. All three flat
  bench runs ended at $500 with zero dust and a verified file digest.
  Both sets of arguments matched the runbook examples.

No installed units, live clocks, real snapshots or accounts were inspected.
No deployment, activation, UI change, order or restart was performed.
