---
ticket: FLEET-781
title: Four-pillar offline shadow CLI fault injection
scope: Linux tests and evidence only
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_accessed: false
---

## Scope and files

- `test/shadow_e2e/four_pillar_chaos_test.go` drives the fault cases and positive controls.
- `test/shadow_e2e/four_pillar_chaos_helpers_test.go` constructs private synthetic tapes, runs child processes and checks receipts.
- `docs/specs/FLEET-781.md` records the contract and evidence.

The standalone `gelt-shadow-fleet` executable handles feed, recovery, options
and capital replay. For clock skew and lifecycle evaluation the existing
compiled `TestClosedLoopDigestDriver` calls the same `main()` with HTTP
rejected and the clock fixed at 2025-07-05 01:00 UTC. Both builds disable
module downloads. The five-second non-race deadline starts after both builds
and includes fixture creation, all child executions and assertions. The
race run allows 15 seconds. Only the fixed-clock child inherits race
instrumentation from the parent test build.

## Faults and controls

1. Remove a product or a whole day, swap frames, truncate or lag the ETF
   snapshot, expose it as 0644 and substitute a symlink for the crypto tape.
   Each fault must exit 1 with the expected operator error, empty stdout and
   unchanged 0600 bytes. A valid extension advances the publication while an
   already-open reader retains the old bytes.
2. Restart against a partial receipt, a missing final brace or a forged
   well-formed crypto digest. Preserve the damaged evidence and valid sibling.
   Reject a temporary path as input. Ignore orphan staging files on an
   identical replay. This models crash residue and replacement visibility,
   without killing processes or simulating a physical power loss.
3. Reject an ETF snapshot one hour ahead and accept equality at the cutoff.
   Replay adjacent intraday captures at close DTE 2, reject 0 and 1, and
   refuse incomplete, surplus, mismatched and same-day mappings.
4. For lowvol, 120d, 120d-signedvar and 120d-conjunction, fixed books trip
   at 500 to 425 and 600 to 510. A millionth of a dollar higher stays active
   despite the same cent display. Exact episode values distinguish the cases.
   The 425 floor coincides with 15% from initial capital. The 600 peak
   isolates drawdown above the floor. At a new high an inverse-volatility
   exit just below 10 dollars freezes actual sizing. Lowvol retains its
   legacy cap clock while all three 120d variants also freeze displayed caps.
   At exactly 10 dollars the sale proceeds. A separate crash and rebound
   leaves both modes halted. Lifecycle must verify each receipt hash and
   demote both books for HARD_BREAKER with Tier 3 locked and shadow routing.

## Evidence

Run under the shared heavy-test lock with Go 1.26.12, disk compiler scratch,
offline module resolution and system temporary directories for test children.

```sh
go test -p 2 -count=1 -exec 'env -u GOTMPDIR' -v -run '^TestFourPillarChaos$' ./test/shadow_e2e
go test -race -p 2 -count=1 -exec 'env -u GOTMPDIR' ./test/shadow_e2e ./test/archcheck
```

Synthetic results grant no trading, collection, spending or activation authority.

On fe269be the focused execution took 4.065782674s (10.00s with builds).
In the full shadow package it took 3.507940789s and 3.408026156s on retry.
The package failed in 67.693s and 96.627s respectively at the unchanged
TestManifestQualifyE2E deadline (5.01s), also observed before changes
(69.296s package). The race run reported shadow passing in 106.329s
(5.554519301s chaos execution) and architecture in 7.188s with 48/49
reachable, no new islands or inversions and zero M2 findings. The enclosing
shell ended with signal 15 after both package results. Offline Python
research passed 122 tests and the scientific suite passed 103.

The single review correction adds an independent audit-mode check. A
synthetic Friday high of 600 falls to 425.000001 on Saturday and exactly
425 on Sunday. The compiled benchmark must record the peak event on
Saturday and the first hard-floor event on Sunday. This catches removal of
the floor predicate even when the combined forward latch would still trip.
The independent capital cases share one deadline and use disjoint temporary
directories, one Go processor per child and the parent test parallelism limit.
On 346e964 the corrected suite executed in 3.865049017s (12.79s with builds).
