---
type: Specification
title: Standalone read-only Alpaca paper account HTTP reader
timestamp: 2026-12-05T00:00:00Z
status: offline-tested-candidate
execution_enabled: false
---

## Scope and source evidence

M6 adds a standalone Go account reader in `pkg/broker`. The publisher's
[Trading API Get Account reference](https://docs.alpaca.markets/us/reference/getaccount-1)
documents the paper HTTPS GET endpoint and the response's account identity,
status, currency, balance strings and blocking flags. The
[authentication reference](https://docs.alpaca.markets/us/v1.1/docs/authentication-1)
distinguishes paper and live credentials and documents the request header
names. These public pages were checked December 5, 2026; no provider response
or actual account information was accessed.

No CLI, daemon, broker switch, MCP registration, telemetry, environment
loader, automated polling, order endpoint, or fallback is introduced.
The reader is not connected to the existing Robinhood code or V2 worker.
It has no execution authority.

## Request and configuration contract

The constructor calls M2's
`config.NormalizePaperAlpacaBaseURL` ([PR #126](https://github.com/Zkrausman/Gelt/pull/126)).
Only its four exact accepted forms produce a reader, and the sole method
always constructs GET to the normalized HTTPS paper origin with fixed
`/v2/account` path, no query or body. It takes caller-supplied key strings
only for that explicit read; the reader does not retain or discover
credentials. Inputs must be nonempty printable non-whitespace ASCII (up to
256 bytes); absent/invalid context, credentials or reader fail closed.

The client owns a fresh HTTP transport without environment proxy, TLS
verification bypass or redirect following, uses TLS 1.2 or later, disables
connection reuse and compression, bounds response headers at 64 KiB, and
uses five-second dial, TLS handshake and response-header timeouts plus the
ten-second HTTP client timeout and caller context. No application-level
retry is performed. A previously cancelled context is rejected before
transport. No response body, URL parameter, raw transport error or credential
is included in returned errors or logs.

## Response boundary

Only HTTP 200 with a single JSON media-type header and no content encoding
(or the single identity encoding), a body at most 64 KiB, and one UTF-8 JSON
object is accepted. Duplicate top-level names, including escaped equivalents,
are rejected. Unknown fields are ignored, not returned or trusted.

A deliberately narrow local projection requires:

- Nonzero lowercase hexadecimal UUID-shaped identifier, recognized documented
  status and USD currency.
- Present cash, equity and buying power strings using bounded signed decimal
  syntax (up to 48 bytes, no exponent, whitespace or float conversion).
- Present actual boolean account-blocked and trading-blocked fields (false
  is distinct from missing/null).

These are local validation limits, not a complete account schema. The result
preserves provider-supplied decimal text exactly, including signed values or
fractional precision. It does not compute, infer or substitute requested
values, positions, buying power, account permissions or execution authority.
A response status or block flag is an observation, not permission to trade.

The error categories are fixed configuration, unavailable read, or invalid
response; failures return an entirely zero-valued result. Non-200, redirect,
transport failure and cancellation/timeout are unavailable reads; invalid
payloads are invalid responses. No raw response is persisted.

## Offline verification and remaining gap

`pkg/broker/alpaca_paper_account_test.go` exercises the actual request shape
using loopback TLS fixtures with synthetic credential strings. The test-only
transport verifies the original URL, method and headers before mapping to
loopback; this mapping is not a production option. A separate test routes
only a socket to an untrusted TLS fixture without relaxing production
certificate verification and checks that no HTTP request reaches it.

Tests cover all accepted base suffixes, rejected endpoints, missing or
invalid credentials, context cancellation, strict TLS policy, destination
and path redirect rejection, HTTP/transport failures, timeouts before headers
and during body, malformed/ambiguous headers, malformed and mis-typed JSON,
missing/null/duplicate fields, decimal preservation, declared/streamed size
limits and sanitized zero results.

Changed production source is only `pkg/broker/alpaca_paper_account.go`.
The new tests and this specification complete the offline candidate.

Actual paper credentials, effective account identity, current permission and
entitlements, endpoint reachability, runtime configuration and account
response compatibility have not been checked. A separate authorized,
read-only paper account check is not part of this task; none was attempted.
The candidate does not enable order operations, establish operational
readiness or certify that a syntactically valid account response belongs to
the owner's intended account.

Go 1.26.1 Linux focused synthetic fixture tests (three repeated runs),
full race-enabled Go tests, vet and compilation passed. Exact-head
independent review and release gates remain separate.
