---
ticket: FLEET-741
title: Offline scheduling and verification for both barbell forward books
base: dc41e47115a0105068a2dc8dd5bb187df1eee547
scope: Offline templates and synthetic shadow receipts
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
activation: false
holdout_accessed: false
---

## Contract

`ops/fleet/systemd/gelt-shadow-barbell.{service,timer}` request a daily
00:15 UTC replay of the published ETF snapshot and complete daily crypto
tape. The service clears the environment, isolates networking and writes
only to the private barbell output directory under the shadow root.
The weekday 22:05 UTC ETF refresh alone cannot advance the crypto cutoff.
The 00:05 UTC crypto collector and the ETF collector remain independent.

`ops/fleet/healthcheck.py` pins all ten templates by exact bytes. It adds
two read-only service checks and verifies both canonical
`gelt.barbell.forward.v1` receipts under `--all-clocks`. Missing both is
optional. A single file or a mismatched pair fails. Directory-relative
reads pin both single-link 0600 files in an owned 0700 directory and
recheck their identities after reading. Compare both tape digests, starts,
counts and cutoff. Count completed NYSE-2025-2027-v1 sessions including
early closes. Do not accept legacy receipts without both history anchors.

Use Fraction for the $50 reserve, $450 total caps, $225 fixed split,
$150–$300 inverse bounds and displayed breaker thresholds. A halted book
can retain a pending exit. These receipts cannot reconstruct all fills.
The [runbook](../runbooks/autonomous-fleet-ops.md) distinguishes file
health from readiness and explains stale and interrupted pairs.

## Synthetic verification

`ops/fleet/test_barbell_healthcheck.py` covers unsafe metadata, replacement
races, clock and accounting failures, unit arguments and failure propagation.
`ops/fleet/test_fleet_ops.sh` builds the real CLI and runs the extracted
command in a disposable home with a fixed clock. Both modes advanced from
91 crypto days and 124 ETF sessions to 92 and 125, then 93 and 125 across
July 4. Missing July 3, ETF-only refresh, a rolling crypto start and a
legacy prior preserved the previous output on refusal.

```sh
python3 -B -m unittest ops/fleet/test_barbell_healthcheck.py ops/fleet/test_healthcheck_edges.py
flock /tmp/zack-gelt-heavy-tests.lock bash ops/fleet/test_fleet_ops.sh
python3 -B scripts/diff_guard.py origin/master HEAD
```

No host unit changes, real tapes, credentials, broker requests or orders.
