---
ticket: FLEET-819
issue: 649
base: 2423039990871452aabfa2c67174e4183dd113a4
scope: Tier 1 frozen account fixtures and offline Paper rehearsal
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_materialized: false
---

# Rehearsing a $500 sleeve in a synthetic $100,000 account

## Input contract

`cmd/gelt-barbell-paper/main.go` accepts one `--sleeve-budget FILE.json`
with an offline opening snapshot. It reads a regular nonempty file of
at most 4 MiB without following the final symlink. The planner receives
the original JSON fields in order, followed by the external ledger, and
applies the [FLEET-816](FLEET-816.md) canonical and accounting checks.
Duplicate options, competing opening ledgers and mixing the option with
fetch mode are errors. The two transport files are unchanged.

An opening account over $500 requires the external ledger. The ordinary
small-book CLI keeps its existing behavior, including post-fill gains.
In mock mode a later fixture can carry its own updated inline ledger.
If absent, the opening ledger is used again. The simulator checks both
snapshots under the journal lock. Dry runs have no journal side effects.

`ops/paper/preflight.py` and `ops/paper/healthcheck.py` bind the exact
ledger bytes to `sleeve_budget_sha256` in the approval manifest. The
separate file must pass the existing private path and stable inventory
checks. Only the operator's 0600 single-link regular file is acceptable.
The read-only gates independently recompute virtual cash and equity
using net positions marked by the snapshot. Both stop at $425 or less
or below $50 virtual cash. Health checks market and limit buys against
both cash balances, caps, entry floors and pending commitments. Sale
proceeds never fund another claim. The BTC floor stays unavailable.

`ops/paper/RUNBOOK.md` describes the new packet and explicit command.
The existing service template cannot supply a budget. No installation,
activation, broker interaction, historical data, credentials or spend
is part of this work.

## Compiled rehearsal

`test/shadow_e2e/capped_core_paper_rehearsal_test.go` adds a separate
fixed-cap control with a five-second deadline after compilation. All
snapshots, marks, receipts and order states are synthetic. Only successful
in-process client-ID lookups are scripted. The rehearsal observes the
cancellation lifecycle without sending a cancellation or submission.

| Step | Required evidence |
|---|---|
| Open | $99,999.75 raw equity, $500 virtual equity, two $225 buys, $50 left and no owner BTC valuation. |
| Off-hours loss | Partial fills use $400. GLD loses $74.51 and the BTC fee costs $0.50. At $99,924.74 account equity the sleeve is $424.99. Pending cancellations retain both claims and a 0600 latch. |
| Terminal cancellations | Confirm both original buy IDs, cumulative fills, net units and cash. Release buy claims and exit exactly 0.001995 BTC while GLD waits for the NYSE open. |
| Restart | Confirm the BTC sale and its USD fee. Despite recovery to $459.00125, the unchanged latch still requires the one-unit GLD exit. |
| Flat | A terminal GLD fill, four recorded fills in total and only 0.000207247 BTC left in the account allow latch release without reentry. |

`cmd/gelt-barbell-paper/main_test.go` covers flag isolation, unsafe files,
the dry-run and mock entry points and changed post-fill inventory.
`ops/paper/test_paper_ops.py` covers approval binding, private paths,
ledger arithmetic, inventory mismatches, cash conservation across claims
and agreement with the compiled planner. This file records the contract
and verification for the eight approved paths.

## Verification on Linux

On base `24230399` with Go 1.26.12 the compiled large-account scenario
took 54.33 ms ordinarily and 192.55 ms with race instrumentation, excluding
compilation. Both runs enforced the five-second deadline. The two focused
CLI tests and all 27 Python ops tests passed, including the compiled
planner comparison. The complete CLI, shadow E2E and architecture packages
passed ordinary testing. Focused vet, repository-wide ordinary tests,
vet, build, new-issue lint and default-text govulncheck passed.

The combined race run passed 57 tested packages. Two timing failures
required separate runs. The ten-minute package timer expired during
`TestSignedVolCapManifestDispatch` and the existing five-second InvVol
benchmark deadline interrupted `TestBarbellInvVolCLI`. Both complete
packages passed separately with the same race instrumentation, assertions
and deadlines. `./test/shadow_e2e` took 107.110 s and
`./internal/barbell500` took 347.660 s.

The blind review of `91187b7c` found a filename regression. The new
test reproduced it with `--forward -snapshot=forward.json`. Counting
parsed flags now preserves such filenames while rejecting repeated
options. After the fix the three focused Go packages, CLI race tests,
focused vet, 27 ops tests, build and new-issue lint passed. The compiled
race rehearsal took 237.77 ms excluding compilation.
