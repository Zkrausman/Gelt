---
ticket: FLEET-546
base: e1c8b9caa86d75fc7a4e8ef29d2cfbb57cf62d3b
scope: user unit templates and offline shadow readiness
tier3_locked: true
reserved_btc: "0.000207247"
paid_llm_usd: "0"
activation: false
---

# Daily shadow simulation and morning checks

## Scope and invariants

Under `ops/fleet/systemd/`, `gelt-shadow-collect.timer` requests
`gelt-shadow-collect.service` at 00:05 UTC. A successful fixed-origin
daily collection queues `gelt-shadow-forward.service` with explicit
manifests, private state, the same tape and mandatory `-spine`.
`gelt-shadow-cobalt.service` exposes the existing GET/HEAD handler on
127.0.0.1:8090 using only the two current projection files. Services
clear the program environment and restrict write access. No Paper flags,
broker wiring, credentials, new feed or service manager changes.

`ops/fleet/healthcheck.py` preserves the prior export and PID contract.
Separate modes check the four exact unit bytes or inspect a quiescent
spine generation. The latter accepts only today's expected relative
current link, checks the daily books and locked lifecycle inputs, and
requires matching simulated shadow sleeves and the owner reserve.
It does not authenticate sources, open SQLite, poll a URL or attest a PID.

`ops/fleet/test_healthcheck_edges.py` and `ops/fleet/test_fleet_ops.sh`
exercise temporary fixtures, rejected mutations, CLI shape, isolation,
clock boundaries, locks, floor and shadow-only routing.
`docs/runbooks/autonomous-fleet-ops.md` separates offline review from
owner-gated installation, first start, inspection and rollback. These
are finite daily runs subject to 3,650 frames, 16 MiB, timeouts and
user-manager availability. No continuous operation is certified.

## Evidence

- `bash ops/fleet/test_fleet_ops.sh` passed, including systemd 259
  offline verify against a disposable root, placeholder dependencies
  and an inert executable. No manager was contacted.
- `python3 -m unittest ops/fleet/test_healthcheck_edges.py` passed.
- An offline Linux build of `cmd/gelt-shadow-fleet` accepted an invented
  daily v4 ETH momentum manifest and six-symbol frames in a temporary
  directory. The explicit live-forward spine consumed one frame, then
  the same prefix with a second frame. Repeating the second input returned
  byte-identical Cobalt output. The shadow check passed against the actual
  disposable projection. Adding `-paper` returned exit 1, activation locked.
- No collection, account or service was run. Actual scheduling, sandbox
  enforcement, public data availability and HTTP reachability remain
  unverified. This document is the ninth changed file.
