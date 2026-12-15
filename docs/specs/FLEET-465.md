---
type: Specification
title: FLEET-465 explicit diagnostic cash intent for L
created: 2026-12-15
status: implementation-candidate
execution_enabled: false
---

# FLEET-465 explicit diagnostic cash intent for L

## Contract

The [FLEET-459 observation command](FLEET-459.md#inputs-and-exits)
accepts one optional trailing `--l-cash-intent` on its options form.
The diagnostic caller can declare a deliberate cash or no-trade choice
for L before the read. The declaration adds
`"diagnostic_intent":"deliberate_cash"` to L's candidate object only.
Omitting it preserves the previous JSON shape and conveys no intent.
No quote outcome or general hold signal implies cash.

All five named contracts remain mandatory, including L's long call.
The flag never selects a strike, suppresses a read or changes a quote
limit. Repeated, valued or misplaced flags, the bars form with the flag,
and missing or invalid call symbols fail before configuration access.
An explicit read still requires separate authorization.

The receipt keeps the caller's declaration separate from `action`,
`reason`, the leg evidence and observation status. All candidates still
skip. V and C use the same put receipts as before. The full observation
can be incomplete because of any candidate.

| L evidence | L reason with or without declared intent | Effect |
| --- | --- | --- |
| Valid indicative quote | `indicative_only` | L remains a diagnostic skip. |
| Required contract absent | `missing_symbol` | Incomplete. |
| Quote or side absent | `missing_quote` | Incomplete. |
| Quote too old | `stale_quote` | Incomplete. |
| Quote too wide or past its page cutoff | `wide_spread` or `quote_after_receipt` | Incomplete. |
| Whole read unavailable or denied | No candidate receipt | Exit 1 with the existing fixed diagnostic. |

An otherwise complete indicative receipt still exits 2. An incomplete
receipt still exits 3. No selector, strategy, live signal, paper order,
OPRA entitlement, service, configuration or funding decision follows
from the declaration. C004 candidates remain inactive.

## Offline verification

The December 15 observation made on [PR #281](https://github.com/Zkrausman/Gelt/pull/281)
had a named L call with a quote age of 519.399981 ms and a five-cent
spread. L skipped for `indicative_only`. V and C skipped for
`quote_skew`, yielding an incomplete observation. The original command
had no cash input. The sanitized receipt SHA-256 was
`0f3fe5639552ab19ecf73ded3e4b800b249dc2b35bc1c368bb8a6d64e372f675`.

The CLI regression reuses its page timing, leg ages and spreads with
fictional symbols and price levels. The cash declaration is an offline
test variation. A separate isolated HTTPS exercise used the sanitized
contract and event metadata, synthetic prices, a local test certificate
and temporary clock and dial overrides. It compared the merged #281
command, the new default and the explicit declaration. Default output
matched byte for byte. Only L's diagnostic intent changed in receipts.
An access denial produced no receipt. No new provider data was acquired.

## Changed files

- `cmd/gelt/shadow_market.go` parses and documents the options-only flag.
- `pkg/shadow/market_observation.go` carries caller intent into L's receipt.
- `cmd/gelt/shadow_market_test.go` checks the paired receipts, observed
  timing, input rejection, error handling and help.
- `docs/specs/FLEET-459.md` updates the command reference. This document
  specifies the diagnostic intent and its verification.

## Local results and review

Before implementation, all seven paired CLI cases rejected the explicit
flag. The error handling and help checks also failed. On implementation
tree `a3fa8107e857fbe07cbd32983b59427f2a9a8dd0`, Linux amd64 with Go
1.26.12 passed all 57 focused tests and subtests in `cmd/gelt` and
`pkg/shadow` with and without the race detector at `-p 1`. All 39
packages passed `go test -race -p 2 -count=1 ./...`. Vet passed and
patch lint reported zero issues.

The isolated HTTPS comparison covered the recorded timing, a missing
call, a stale quote and denied access. Eleven help and invalid-input
checks on the binary without overrides opened no sockets or credential
files. Independent functional and adversarial reviewers found no
blocker or high-severity issue in the five-file implementation diff.
This evidence predates this closeout section. The final commit requires
fresh review and verification, designated Astra review and hosted CI.
