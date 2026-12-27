---
ticket: FLEET-777
title: Offline daily LowVol shadow lifecycle clock
base: af16deda3633b39a3cda06e114f64185892d6d96
scope: Review-only systemd templates, read-only health checks, disposable tests and operator documentation
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_accessed: false
---

## Daily contract

The nonpersistent 00:25 UTC timer orders its offline oneshot after the
00:15 forward service, which can run for 15 minutes. Ordering can delay
evaluation and cannot start a missed predecessor. The cleared shell checks
the ETF pointer and crypto cutoff and verifies both scheduled default
LowVol receipts against the selected tape hashes before replay.

| Mode | File under `barbell-forward/` | Strategy |
| --- | --- | --- |
| fixed | `barbell.forward.json` | `barbell500-volcap-lowvol` |
| invvol | `barbell.invvol.forward.json` | `barbell500-volcap-lowvol-invvol` |

There is no conjunction selector. The existing evaluator independently
replays both receipts and creates a new file exclusively. The first run
writes `barbell-lifecycle/barbell.lifecycle.json` directly. Subsequent
runs stage a new file in a private sibling directory under
`barbell-lifecycle/` and rename it over the report only after success.
Refusal preserves the prior output. A stale receipt fails health from
UTC midnight even when the next timer has yet to fire.

## Files and evidence

- `ops/fleet/systemd/gelt-barbell-lifecycle.service` and
  `ops/fleet/systemd/gelt-barbell-lifecycle.timer` define the isolated
  command, ordering and schedule.
- `ops/fleet/options_audit_health.py` pins both units by SHA-256 and checks
  optional lifecycle metadata. `ops/fleet/healthcheck.py` connects the
  template and all-clock probes. Require private owned 0700/0600 paths,
  a single-link regular file of 1–65536 bytes, current cutoff, locked
  shadow-only unqualified header and books, both tape pins and exact
  receipt hashes. Absence supplies no readiness evidence.
- `ops/fleet/test_options_audit_healthcheck.py` covers pin drift, unsafe
  paths, protected environment aliases, malformed and stale receipts.
  `ops/fleet/test_barbell_healthcheck.py` exercises the service shell with
  disposable July 2025 inputs. A 00:24 fixed update and yesterday's or
  absent inverse at 00:25 must leave the prior inode and bytes intact
  and fail both probes. Changed tape bytes must fail. Matching receipts
  permit publication, next-day replacement and a same-day retry.
- `ops/fleet/test_fleet_ops.sh` checks fourteen templates and builds a
  disposable Go overlay supplying the fixture clock at the evaluator's
  call site. Production sources and the evaluator remain unchanged.
- `docs/runbooks/autonomous-fleet-ops.md` describes the missed-run hold
  and authorized operator quarantine of complete pre-sidecar generations.
  No timestamp reconstruction or host action is part of this ticket.
- `docs/specs/FLEET-777.md` records the offline scope and verification.

## Reproduction

Run at the checkout root with Go 1.26.12 and the reviewed Python sibling.

```bash
python3 -B -m unittest ops.fleet.test_barbell_healthcheck ops.fleet.test_healthcheck_edges ops.fleet.test_options_audit_healthcheck
flock /tmp/zack-gelt-heavy-tests.lock env GOFLAGS=-buildvcs=false GOTMPDIR="$HOME/.cache/gotmp" bash ops/fleet/test_fleet_ops.sh
```

All data in the lifecycle drill are synthetic. No activation, broker,
order, spend, sealed data, deployment or change to trading authority.

## Local results

All 68 focused Python checks and the fleet operations harness passed,
including isolated systemd verification and the compiled two-day drill.
Go 1.26.12 lifecycle and routing tests passed with and without the race
detector. Build, vet, new-findings lint and govulncheck passed. The
architecture check retained 48/49 reachability with zero new islands,
zero layer inversions and zero M2 findings. The three offline research
suites passed 122 tests and the scientific suite passed 103.

The initial full local Go run ended by signal 15 without a verdict.
The focused reruns cover the evaluator and router. Require full hosted
CI on the proposed source before merge.
