---
ticket: FLEET-694
status: DRAFT
scope: shadow fleet templates
evidence: synthetic
tier3_locked: true
---

# Explicit Cobalt ETF report

`ops/fleet/systemd/gelt-shadow-cobalt.service` passes one assignment
through `/usr/bin/env -i` before the executable. The existing Cobalt
startup reader receives
`GELT_COBALT_ETF_FORWARD=%h/.local/state/gelt-shadow/etf-forward/etf.forward.json`
after systemd expands the home specifier. The command retains the
read-only console, loopback address, fleet and lifecycle paths, address
families and hardening. No credentials, discovery, UI or runtime changes.

`ops/fleet/healthcheck.py` pins the complete service bytes to SHA-256
`10275d4bb0bc7ac7804d54cddc960b085ab8f479f5006d47ab3d653285a17d7f`.
The templates probe checks only metadata along the fixed path under the
invoking user's absolute home. A missing component is allowed before
publication. Existing parents must be directories and the leaf must be
a single-link regular file. Links, traversal and unexpected unit bytes
fail the check. This is a point-in-time preflight. It cannot confirm
installed configuration, report contents or a running process's environment.
`docs/runbooks/autonomous-fleet-ops.md` records these limits.

## Synthetic verification

* `python3 -m unittest ops.fleet.test_healthcheck_edges -v` checks the
  exact opt-in, absent and regular files, altered assignments, relative
  homes, dangling links and linked parents in disposable roots.
* `bash ops/fleet/test_fleet_ops.sh` checks service arguments, loopback
  and hardening, and exercises the real `--templates` CLI against temporary
  copies with a relative assignment and a symlinked report.

Both checks passed offline. No live unit, credentials, actual report,
listener or deployed UI was inspected or changed. Deployment requires
separate authorization.
