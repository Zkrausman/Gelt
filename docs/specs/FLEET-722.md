---
title: "FLEET-722 — Companion ETF digest and fleet health checks"
status: implemented
pillar: B
risk: routine
scope: synthetic fixtures and repository template only
tier3_locked: true
activation: false
---

## Morning review

`gelt-shadow-fleet -op daily-digest -shadow-root /absolute/private/root`
preserves the primary `etf` projection and adds `etf_lowvol`. The optional
clock uses the $225, 5 bps book and the same completed-session calendar.
It reports status, session date, holding, target and equity in decimal
cents. Its verified strategy is `macro6_lowvol_60` and its qualification
is `NOT_QUALIFIED`. The Markdown brief adds one line.

A missing, unsafe, malformed or mismatched companion yields only
`{"status":"unavailable"}` for that clock. The primary, crypto, options
and embedded pin checks continue independently. Reads use the existing
private directory handle and bounded single-link 0600 file checks.
Neither output includes raw publications, filesystem paths or tape hashes.

## Pair validation

The companion must be a canonical `gelt.etf.lowvol.forward.v1` publication
with the frozen strategy, qualification, Tier 3 lock and shadow-only route.
Both files must agree on tape SHA-256, calendar and as-of time. The digest
checks the session schedule against the exchange calendar. The healthcheck
compares the two schedules and retains the primary's existing freshness
policy. A split generation remains unavailable until the publications agree.

Both readers verify the six sleeve and fee combinations, position and
target consistency, cash-only equity, positive marks, fee equality,
nonnegative implied starting cash, entry limits and absence of fills on
pending decisions. They reconcile the SPY return across all books and
the implied closing and purchase prices for each shared symbol. They use
exact Decimal or Fraction arithmetic before any display rounding.

The published summaries omit prior balances, closing bars and full trade
history. These checks establish consistency of the published balances.
They cannot independently reconstruct historical cash flows or prove
that the digest identifies an authentic source tape.

## Operations

The repository ETF service template passes `-lowvol` only to the offline
simulation after a successful collection receipt. Its SHA-256 is pinned
in `ops/fleet/healthcheck.py`. No installation or activation is included.

* `--etf-forward` accepts a valid legacy primary by itself. A present
  companion must also pass validation.
* `--all-clocks` retains `etf_status` and adds `etf_lowvol_status`. Absence
  leaves the original health checks unchanged. A present companion adds
  the `etf_lowvol` integrity check. Failure makes overall health false
  while preserving independent clock results. A valid pair shares the
  primary freshness status. A stale primary still fails its own check.

## Changed files and verification

* `cmd/gelt-shadow-fleet/daily_digest.go` and `daily_digest_test.go` cover
  the projection, validation and isolated refusal behavior.
* `test/shadow_e2e/daily_digest_e2e_test.go` uses the compiled simulator
  and digest to test both formats and unchanged private fixture trees.
* `ops/fleet/systemd/gelt-shadow-etf.service`, `ops/fleet/healthcheck.py`,
  `ops/fleet/test_healthcheck_edges.py` and `ops/fleet/test_fleet_ops.sh`
  cover the template, pinned bytes, mocked collection handoff and offline
  publication checks.

Only synthetic fixtures were used. No real clock, credentials, sealed
evaluation data or running services were inspected.

Linux verification passed on Go 1.26.12. The compiled publisher and
digest test completed in 1.02 seconds including build. All 29 Python
tests and the offline fleet script passed, including the mock service
handoff and actual synthetic ledger validation. Both full Go suites
(standard and race), build, vet, patch lint and text-mode govulncheck
passed under the shared lock.

```sh
go test -race -p 2 ./cmd/gelt-shadow-fleet/... ./test/shadow_e2e/... ./test/archcheck/...
python3 -m unittest ops/fleet/test_healthcheck_edges.py
bash ops/fleet/test_fleet_ops.sh
```
