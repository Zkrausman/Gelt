---
type: Specification
title: M12 explicit read-only options-chain lookup
timestamp: 2026-12-06T00:00:00Z
status: implementation-candidate
execution_enabled: false
---

The existing `gelt options-chain UNDERLYING EXPIRY FEED PAGE.json [...]`
remains offline and reads no credentials. The distinct `gelt options-chain
--lookup UNDERLYING EXPIRY FEED` mode has three explicit operands, validated
before loading credentials, no default feed/expiry and no fallback or polling.
Static help describes both modes without any I/O.

Only explicit lookup reads the current project-directory `.env`. The loader
requires a private regular file on Linux, refuses symlink/changed pathname
identity, and limits reads to 16 KiB. It parses only literal unquoted assignments
for `APCA_API_BASE_URL`, `APCA_API_KEY_ID`, `APCA_API_SECRET_KEY`, rejects duplicate
required fields, missing/invalid configuration, whitespace, control/expansion
characters and overlong credentials. It does not source a shell, load global
configuration, mutate process environment, log credentials or write files.
The canonical base is validated against #126's exact paper URL allowlist. This
is a configuration guard, not independent proof of account identity or
credential classification.

The lookup delegates to #131's existing fixed GET-only `ReadChain` implementation.
The options data destination is Alpaca's separate fixed HTTPS market-data
origin (`data.alpaca.markets`), not the paper account service; the validated
paper base cannot redirect the request or choose another provider. Existing
TLS/redirect/proxy, timeout, three-page, response-size, cursor, exact selection,
missing-field and sanitized-error boundaries remain unchanged. No account or
order call is added and no order or execution authority follows from the output.
No actual provider lookup was made in this implementation; production
entitlement, feed freshness, endpoint interoperability and account identity
remain unverified.

Changed files: `cmd/gelt/main.go`, `cmd/gelt/offline_help.go`,
`cmd/gelt/options_chain_fixture.go`, `cmd/gelt/options_chain_lookup.go`,
`cmd/gelt/options_chain_lookup_test.go`, `pkg/broker/alpaca_options_reader.go`,
`pkg/broker/alpaca_options_lookup_test.go`, and this specification.

Verification uses isolated synthetic credentials and fixtures, CLI injection
seams, plus the existing fixed-host local HTTPS `httptest` transport. Tests
cover configuration rejection, no calls on invalid selections, retained offline
mode, two-page bounded output, missing fields, sanitized failures and partial
output detection. No project credential contents appear in fixtures or logs.

Linux Go 1.26.1 focused CLI/broker tests, `go build ./...`, `go vet ./...`,
`go test -race ./...` (CLI 58.714s, broker 3.067s) and `git diff --check`
passed. A compiled executable in an isolated synthetic directory with an
empty inherited environment confirmed the unchanged offline output, static
help and fail-closed explicit lookup with invalid `.env`. No real provider
request or credential value was recorded. Candidate awaits independent review.
