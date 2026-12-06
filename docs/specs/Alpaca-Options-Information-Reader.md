---
type: Specification
title: Bounded read-only Alpaca options information reader
timestamp: 2026-12-05T00:00:00Z
status: offline-tested-candidate
execution_enabled: false
---

## Scope and public evidence

M7 introduces a standalone, human-facing text reader in `pkg/broker`.
The following mutable publisher references were checked December 5, 2026:

- [Get Option Contracts](https://docs.alpaca.markets/us/reference/get-options-contracts):
  paper contract metadata and pagination.
- [Option Chain](https://docs.alpaca.markets/us/reference/optionchain):
  market-data snapshots by underlying, feed and expiry filters.
- [Option Snapshots](https://docs.alpaca.markets/us/reference/optionsnapshots):
  market-data snapshots by named contracts.
- [Historical Option Data](https://docs.alpaca.markets/us/docs/historical-option-data):
  the indicative feed uses derived observations, unlike the subscribed OPRA feed.
- [Authentication](https://docs.alpaca.markets/us/v1.1/docs/authentication-1)
  and [November 10 feed-default update](https://docs.alpaca.markets/us/changelog/2026-11-10-opra-feed-b3cd237):
  credential headers and subscription-dependent defaults.

This is not a provider connection, order operation, option selection strategy,
permission or subscription check. No CLI registration, background polling,
strategy, account loader, telemetry publication, persisted data, broker
fallback or execution integration is included.

## Local read contract

The constructor reuses M2's exact paper URL normalization; market data uses
the separate fixed HTTPS data origin, not the paper account service. The
three named methods are limited to GET with no request body:

| Method | Fixed path and local query scope |
| --- | --- |
| ReadContracts | Paper `/v2/options/contracts`, one explicit underlying/root, exact expiry, active status. |
| ReadChain | Data `/v1beta1/options/snapshots/{underlying_symbol}`, same explicit root/expiry, explicit feed. |
| ReadSnapshots | Data `/v1beta1/options/snapshots`, 1–16 distinct explicitly named contracts, explicit feed. |

The input grammar deliberately admits only 1–6 uppercase alphabetic root
characters and the narrow unpadded contract-symbol example shape already
used by local fixtures: six date digits interpreted in 2000–2099, call/put
letter, eight strike digits not all zero. Dates must be valid calendar dates.
For metadata, the local fixture convention interprets strike digits in
thousandths and requires the reported strike to match. This is not a complete
OCC symbology or adjusted-contract parser; unsupported roots/adjustments fail
closed. No current-date eligibility assumption or recommendation is made.

Only explicit `indicative` or `opra` is accepted; no default selection or
entitlement fallback occurs. Requested feed is shown as a declaration, not
proof of actual entitlement, freshness or completeness.

## Transport, pagination and response boundaries

M6's dedicated HTTP client construction is extracted unchanged into a private
shared factory. The reader does not retain credentials or read environment
configuration. Per-HTTP-request timeout is ten seconds (with five-second
dial, TLS and response-header bounds), and the complete multi-page read uses
a 20-second context cap. The same TLS verification, no environment proxy,
no redirects, no application retries, no keepalive reuse and no automatic
compression apply.

Each page requests at most 50 records; at most three pages and 256 KiB per
response body are allowed. The only continuation value comes from the prior
response, is encoded as a query value, and must be nonempty visible ASCII
of at most 512 bytes, not a literal key or secret echo. Repeated cursors,
nonterminal empty pages, duplicate symbols, overfull pages, absent/malformed
terminal tokens and out-of-selection symbols fail closed. A null token ends
the read; null on page three is valid, but continuation on page three returns
a page-limit error and no partial report. Tokens are never displayed or
returned. All other failures also return an empty report and fixed error.

HTTP 200, one JSON content type and identity/no content encoding are required.
The reader checks bounded UTF-8 JSON, duplicate names (including nested or
escaped equivalents), and a maximum token-tree nesting depth of 16. It
rejects mismatches against the requested symbol/root/expiry and validates
the exact fields used in the text projection, not every upstream schema
field. Unknown fields are not displayed.

Numeric strings and JSON number lexemes retain original decimal precision;
bounded exponents on observations are compared as exact rational values,
never converted through float64. Quote pairs reject negative or crossed
values; complete present quote/trade objects require valid timestamps and
their primary prices. Sizes, dated interest/close observations, implied
volatility and individual Greeks are validated when present. Missing/null
quote/trade objects or missing optional observations are shown as N/A, not
zero. A malformed present value is an error rather than invented or silently
substituted data. The optional contract interest/close value and date pairs
must both be supplied or both unavailable.

The bounded display sorts by symbol, includes the declared selection and feed,
record/page counts, provider-reported metadata, quote/trade times and available
Greek/IV fields. Explicitly requested but absent snapshot symbols get N/A
rows. An empty complete response says coverage and eligibility are unverified.
The report contains no execution advice, ranking, route, credential, raw body,
or permission authority. The provider's reported tradable flag is not a
Gelt authorization decision.

## Verification and changed files

- `pkg/broker/alpaca_options_reader.go`: named endpoints, strict decoding,
  bounded pagination and human text.
- `pkg/broker/alpaca_options_reader_test.go`: synthetic local TLS fixtures
  that check original host, request shape and query before loopback mapping.
- `pkg/broker/alpaca_paper_account.go`: behavior-preserving factory extraction
  reused by both readers; M6 tests remain intact.

Tests include all three response forms, exact decimal preservation, no
credential/cursor exposure, explicit feed, missing observations, empty
results, page cap/size/duplicates/repeated cursor/nonprogress, malformed
responses, wrong symbols and date, negative/crossed prices, HTTP and
redirect failures, body boundaries and timeout. All HTTP traffic in these
tests is synthetic or loopback; no provider request is made.

M6's separate actual account observation remains unavailable. Paper
credentials and explicitly authorized use of them for these data reads,
market-data entitlement (including feed access), current provider
response compatibility and connectivity remain unverified. No environment
or credential discovery is attempted here. This candidate is independent
of account observation and does not establish operational readiness.

Go 1.26.1 Linux: the focused options and M6 account regression suites
passed three repeated runs. Full race-enabled Go tests, vet and compilation
passed. Exact-head independent review and release gates remain separate.
