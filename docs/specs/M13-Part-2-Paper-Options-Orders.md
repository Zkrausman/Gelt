---
type: Specification
title: M13 Part 2 paper options order adapter and receipt journal
timestamp: 2026-12-08T00:00:00Z
status: implementation-candidate
execution_enabled: paper-only-explicit
---

## Authority and scope

Gelt AGENTS.md Tier 2 and the Brain project roadmap
([knowledge/projects/gelt.md at 234fe3a](https://github.com/Zkrausman/ai-brain/blob/234fe3af8709244d8ad7debb70adefe8ef314419/knowledge/projects/gelt.md))
authorize paper lifecycle engineering. Tier 3 remains locked. This candidate
adds a manually invoked adapter and does not wire a strategy, daemon, risk
promotion, telemetry, or a real-money route. M13 Part 1's fictional receipt
decoder, fixtures and CLI are unchanged.

## Implemented behavior

- Single or 2–4 legs, day limit only, explicit option contract, side and
  position intent; whole positive quantity (at most 1,000 contracts per leg),
  reduced integer ratios 1–8, common underlying, unique symbols, bounded
  nonzero cent price (up to 10,000 absolute). Single-leg price is positive;
  signed multi-leg price denotes debit or credit. No market orders,
  fractional quantities, equity legs or order replacement.
- Exact existing paper-origin allowlist at construction and before every
  request; validated credentials, TLS 1.2 minimum, no configured proxy,
  redirects, or stale reused connections. No configurable order routes.
- Fixed POST orders, GET order by broker UUID, GET by client order ID
  (with bounded nested follow-up for an unnested multi-leg response),
  GET one bounded open options page (50, not an exhaustive listing), and
  DELETE after an open supported option order is observed. A successful
  DELETE is a cancellation-request acknowledgment only; poll to confirm.
  Unsupported or inconsistent responses fail closed rather than being
  interpreted as successful orders. No automatic retry.
- Required caller-supplied client ID (restricted 1–48 characters) is sent
  as Alpaca's client_order_id; use the same ID for reconciliation after
  ambiguity. This relies on provider uniqueness, not a claim of exactly-once
  execution across distinct journals or processes. Non-success HTTP status
  has a typed sanitized error; transport or malformed response is ambiguous.
  Provider or transport text and credential fields are not returned.
- Bounded 256 KiB JSON responses; exact named fields, duplicate rejection,
  quantity/status/limit/fill validation, matched identities and order shape.
  Unknown provider fields are not exposed. Fill quantity is a cumulative
  order-unit observation, not separate execution events or a P&L estimate.
  Unsupported provider shapes (including non-day-limit orders) are errors,
  not silently partial lists.

## Journal and CLI

Paper receipts deliberately use M13 Part 1's summary vocabulary
(source/state/requested quantity/acknowledgment/recorded fill quantity) with
a separate paper request and provider observation schema. A paper receipt
cannot be replayed as a fictional fixture or integrated into the operational
shadow-trade store. A rejected/canceled status is present in the observation;
it does not synthesize a fill or a successful trade. The cancel receipt marks
only the accepted cancel request and retains the pre-delete observation.
RoundTripPaperOrderJournal validates and canonicalizes the bounded 64 KiB
receipt with strict field and nested duplicate checks. SavePaperOrderReceipt
atomically creates a private (0600) file; it does not replace other evidence.
SubmitJournaled durably creates an intent file before any POST, then atomically
replaces that same file only after verified acknowledgment. On an ambiguous
request the intent remains; later observations can be saved separately.
Existing journal paths prevent a second journaled submit. The caller selects
a new path in an existing operator-controlled directory; no concurrent
external modification of that directory is supported. File and directory
sync failures are surfaced (a post-rename failure may leave the new file).

`gelt paper-order [--dry-run] REQUEST.json` is default dry-run, with strict
bounded local JSON and no credentials/network reads. The only submitting
syntax requires both literal flags `--submit-paper --confirm-paper` and an
explicit new journal path. Only this path reads APCA_API_BASE_URL,
APCA_API_KEY_ID and APCA_API_SECRET_KEY from the process environment; there
is no implicit .env load, shell sourcing, alternate credential fallback or
secret output. No provider requests or paper orders were made in delivery.
Actual provider availability, account classification, entitlement, and order
interoperability are not established by fixtures.

Reviewed public contract: [create order](https://docs.alpaca.markets/us/reference/postorder),
[get by ID](https://docs.alpaca.markets/us/reference/getorderbyorderid-1),
[get by client ID](https://docs.alpaca.markets/us/reference/getorderbyclientorderid),
[list orders](https://docs.alpaca.markets/us/reference/getallorders-1),
[multi-leg rules](https://docs.alpaca.markets/us/docs/options-level-3-trading).
No provider connection used to review documentation.

## Changed files

- pkg/broker/alpaca_paper_order.go: typed request and bounded fixed paper routes.
- pkg/broker/paper_order_receipt.go: validated observation receipt, atomic
  journal and pre-submit intent.
- pkg/broker/alpaca_paper_order_test.go: TLS loopback fixture tests for single
  leg and multi-leg, partial/full/rejected responses, lookup/list/cancel,
  ambiguous submissions, bad config, malformed payloads, redirect, concurrent
  submission/read, and atomic roundtrip.
- cmd/gelt/paper_order.go, paper_order_test.go, main.go, offline_help.go:
  explicit CLI/help and mock-only execution gate.
- This specification.

## Verification and initial review

Initial base: 7108c0242257fc0adb197f0201f72f09451885d1. Initial reviewed code:
88bb65455353f809e088d7e26d7a386d77e39097. Focused regression tests (including
unchanged M13 Part 1), Go race, vet, build, changed-code golangci-lint 2.15.0,
and diff check passed. The desktop Go 1.26.8 text-mode govulncheck identified
12 reachable standard library vulnerabilities; rerun with CI's Go 1.26.11
via per-command GOTOOLCHAIN (no module/desktop Go change) returned exit 0,
zero reachable vulnerabilities. Initial distinct functional and adversarial
read-only reviews both explicitly reported no blocker/high findings.
Rebased on refreshed origin/master 588373ec1a4d3b9015174adad2624f69180fc645
without conflict. Additional nested multi-leg lifecycle test and this specification are part
of the final review packet; the exact final-head verification receipt is
recorded separately in the PR delivery notes after that review.

## Merge-gate refresh

The prior final reviewed head f37d71e1dee6b175b2e0e7187d5dfc1285302280 against
588373ec1a4d3b9015174adad2624f69180fc645 received separate clean final
functional and adversarial reviews, passed the full Linux local suite under
Go 1.26.11 and passed [PR CI](https://github.com/Zkrausman/Gelt/actions/runs/48099637261).
Before owner-authorized merge, a fresh fetch found master at
3ff0af283eb5ee96f6d83f1f719bf58da4abfdf8. The ticket commits rebased
without conflict. Final review, local verification and hosted CI must
be repeated on the refreshed exact head and base; the merge receipt is
recorded outside this reviewed source.
