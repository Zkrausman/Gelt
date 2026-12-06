---
type: Specification
title: Offline synthetic option input and shadow journal fixtures
timestamp: 2026-12-05T00:00:00Z
status: test-only-candidate
execution_enabled: false
---

## Scope and fixture provenance

M4 adds a bounded Go test-only fixture harness in
`pkg/shadow/offline_option_fixture_test.go`. The supplied
`m4-fixture-spec.zip` was unavailable: the reported Library transfer returned
HTTP 403, and no local copy was found. That transfer was not retried. This
locally authored replacement matrix is not the unavailable 18-case pack and
does not claim its coverage or approval.

The baseline symbol is the synthetic option example in
`pkg/options/options_test.go`; the fixture journal uses the existing isolated
`NewStore`, private `addTrade` and `Load` test seams demonstrated in
`pkg/shadow/shadow_test.go` and `pkg/shadow/journal_atomic_test.go`.
No provider observations, real account settings, or operational records are
used. Production code is unchanged.

## Fixture-only validation

The matrix uses a deliberately narrow unpadded ASCII symbol example format:
an uppercase alphabetic root, six date digits interpreted in 2000–2099,
one call/put letter, and eight strike digits other than all zero. This is
not a complete OCC parser, adjustment rule or evidence of a listed contract.

The fixture uses a fixed ISO calendar date, with expiry strictly later
than the fixture date. This local rule is not a market session or expiry
eligibility policy. Quotes are integral synthetic cents: bid nonnegative,
ask positive, bid no greater than ask, and ask bounded to 1,000,000 cents.
Quantity is finite, integral, and in the fixture range 1–8. These arbitrary
bounds constrain tests, not a trading, pricing or risk policy.

The 25 explicit cases include four accepts (repository example, zero bid,
locked quote, future leap day) and 21 rejects (malformed symbol, invalid
calendar/as-of, same-day/past expiry, negative/crossed/zero or over-bound
quotes, zero/negative/nonintegral/nonfinite or over-bound quantities).

## Deterministic journal exercise

Each accepted fixture produces one fixed synthetic CLOSED record in a
test-owned temporary journal. It contains fixed identity and calendar
timestamps; no fill, pricing, PnL or promotion behavior is modeled. Quote
values are validation-only, not execution observations. Rejected inputs
must return a named fixture error and no record, preserve the exact journal
bytes, and, if initially absent, create neither journal nor sidecars.

Two independent runs must produce the same ordered four records and exact
journal bytes after reopening via a fresh Store instance. This demonstrates
only persistence of test records and fixture-local rejection before append.
It does not establish that the production Store validates option symbols,
quotes or quantity, or that any real input is safe for admission.

## Verification

Go 1.26.1 Linux: ten repeated focused fixture runs, full race-enabled
Go tests, vet and compilation all passed. Exact-head independent review and
release gates remain separate. No operational runtime access,
provider calls, account checks, deployment, admission, or order operations.
