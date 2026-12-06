---
type: Specification
title: M12 options-chain offline fixture viewer
timestamp: 2026-12-06T00:00:00Z
status: implementation-candidate
execution_enabled: false
---

`gelt options-chain UNDERLYING EXPIRY FEED PAGE.json [PAGE2.json [PAGE3.json]]`
views explicitly supplied response bodies in declared page order only. The
existing #131 bounded JSON parser, snapshot field validation and sorted display
format are reused. No HTTP client, credentials, configuration discovery,
provider lookup, account assertion, order or execution integration is added.
Live lookup, source authenticity, entitlement, freshness and linkage between
page files are unverified. The feed is only a supplied declaration.

Each page is a JSON object with `snapshots` and `next_page_token` as in #131,
limited to 256 KiB and 50 records; one to three regular input files are admitted
on Linux. Nonterminal pages require a nonempty unique valid cursor and records;
only the final supplied page may have a null cursor. Duplicate contracts,
wrong identity, malformed/oversize responses, missing continuation, or cap
exhaustion fail without a report. Cursor text and unknown fields never print.
Missing observations are `N/A`, not fabricated zeros; numeric source lexemes
and canonical UTC timestamps are preserved by the existing formatter.

Changed files: `cmd/gelt/main.go`, `cmd/gelt/offline_help.go`,
`cmd/gelt/options_chain_fixture.go`, `cmd/gelt/options_chain_fixture_test.go`,
`pkg/broker/alpaca_options_reader.go` (shared cursor shape helper only),
`pkg/broker/alpaca_options_fixture.go`, `pkg/broker/alpaca_options_fixture_test.go`,
and this specification.

Verification: synthetic fixture tests exercise parsing, compact displayed fields,
local page ordering and termination, duplicate/invalid/malformed cases, empty
results, file preservation and fixed error output. Existing #131 TLS httptest
reader tests are retained; no live lookup is tested or claimed.

Linux Go 1.26.1 checks passed: focused `TestOptionsChainFixture`,
`TestReplayOptionsChainFixture` and retained `TestOptionsReader` tests;
`go build ./...`, `go vet ./...`, `go test -race ./...` (CLI 55.774s,
broker 2.679s), and `git diff --check`. A freshly built executable was also
invoked with an isolated HOME and empty inherited environment against a local
synthetic DEMO JSON page; it reported one record and N/A observations, and
static help succeeded. This is an offline candidate awaiting independent review.
