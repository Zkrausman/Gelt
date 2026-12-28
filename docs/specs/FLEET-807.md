---
ticket: FLEET-807
issue: 629
risk: high
tier: offline
status: offline-candidate
---

# Durable off-hours Barbell Paper breaker

## Contract and files

- `internal/barbellpaper/mock.go` locks the journal before planning either account fixture. Both simulator entry points and the optional pricing path share this logic. Stateless dry runs are unchanged.
- `internal/barbellpaper/journal.go` persists the first validated account touch at or below $425.00 or a `breaker_halted` receipt, including a cycle with no orders. The fixture clock, receipt bar and state, reason and account equity form the canonical trigger. Its SHA-256 covers the compact trigger JSON. A synced 0600 temporary file replaces `breaker-latch.json` by rename followed by directory sync. A malformed, mismatched, noncanonical, wrong-mode or symlinked entry holds the journal.
- `internal/barbellpaper/lifecycle.go` checks the durable terminal cycle and exact reconciled balances after sleeve release. Only a confirmation strictly after the breach can clear the latch. An empty plan, a lookup acknowledgement or an untracked flat snapshot alone cannot release it. After all strategy units and open commitments clear, the simulator revalidates the marker, unlinks it and syncs the directory. The clearing invocation still forbids buys.
- `internal/barbellpaper/latch_test.go` covers the boundary, reboot, closed sessions, partial exits, cancellation, integrity and recovery. This spec records scope and evidence.

A rebound to $460 with an active target still forces priority market exits.
The existing NYSE calendar, crypto minimum, $50 reserve, exact fee checks
and 0.000207247 BTC owner floor apply. A pending buy requires the original
identity, cancellation if open, terminal verification and settlement before
flattening. All exchanges use local scripts pinned to
`https://paper-api.alpaca.markets`. Receipts require `ROUTE_SHADOW_ONLY`,
`tier3_locked: true` and `NOT_QUALIFIED`. No credentials, historical tapes,
broker access, spending or activation are involved.

## Evidence

Synthetic July 2025 fixtures exercise the $425.00 close, a $460.00 reopen,
a 0.000100000 BTC sale above the protected floor, exact $459.95 cash after
fees and a half-share ETF exit carried through a holiday. The existing
cents-only contract rejects $425.000001 without latching. $425.01 is valid
and stays unlatched.

On base `ccead484` with Go 1.26.12, race tests for `./internal/barbellpaper`,
`./cmd/gelt-barbell-paper` and `./test/archcheck` passed. Scoped and full
vet, build, new-findings lint (v2.15.0) and govulncheck (v1.10.0) passed.

The first `TestFourPillarBarbellChaosSoak` race run failed only at the
empty-directory assertion in `test/shadow_e2e/four_pillar_barbell_soak_test.go:241`.
Both 302 and 500 lookups left only `breaker-latch.json` after a $425.00
breach. Under the revised #629 scope the assertion now requires exactly
that file, mode 0600 and byte-for-byte agreement with the fixture trigger
and its independently computed digest. Any order journal still fails.

The corrected soak passed normally and under race detection. On `01488ef`,
a second $425.00 breach at the exact time of a prior flat confirmation
lost its latch on an unverified $460.00 snapshot one second later.
`TestBreakerLatchEqualConfirmation` reproduced that failure before the fix.
It now preserves the original marker until a later verified sale.
`TestBreakerLatchLaterPostInSameInvocation` confirms a terminal buy
cancellation with a later flat post-snapshot still releases the claim
and latch without reentry.
