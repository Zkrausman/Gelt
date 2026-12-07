---
type: Specification
title: M25 bounded options-chain pagination and filters
timestamp: 2026-12-07T00:00:00Z
status: implemented
execution_enabled: false
---

# M25: Bounded options-chain pagination and filters

## Behavior

The explicit read-only command accepts optional filters after `--lookup`:

```text
gelt options-chain --lookup UNDERLYING EXPIRY FEED \
  [--strike-min PRICE] [--strike-max PRICE] [--type call|put] \
  [--max-pages N] [--json]
```

Flags can appear before or after the three required operands. Unknown or
duplicate flags, missing values, invalid decimals, reversed bounds, invalid
types, and page counts outside 1 through 50 fail before credentials are read.
Strike bounds are exact nonnegative decimal strings. The default page count is
20; an explicit count may be at most 50. Chain requests ask Alpaca for 100
snapshots per page and use its `strike_price_gte`, `strike_price_lte`, and
`type` query filters when supplied.

Every returned option symbol is checked against the requested underlying,
expiry, and filters. Malformed, out-of-filter, duplicate, incomplete, or
over-limit pagination results fail with no partial report. Each market-data
response body is limited to 2 MiB. The offline fixture and supplied-snapshot
readers keep their existing 256 KiB input limit.

`--json` emits the validated selection, page and record counts, and the
sanitized report text as JSON. Credentials and page cursors are not included.
The existing fixture mode remains offline and unchanged.

## Safety boundary

This change extends the existing GET-only Alpaca options-market-data reader. It
adds no account or order request, execution route, strategy, credential source,
or live endpoint. A validated paper base remains required for explicit lookup,
while data requests use the reader's fixed HTTPS market-data origin. No provider
request or credential use was performed during implementation or tests.

## Changed files

- `cmd/gelt/options_chain_lookup.go`: strict flag parsing and JSON output.
- `cmd/gelt/options_chain_lookup_test.go`: flag validation, dispatch and JSON tests.
- `cmd/gelt/options_chain_fixture.go`: command help and separate offline/live
  response-size descriptions.
- `pkg/broker/alpaca_options_reader.go`: chain query filters, exact local
  validation, 100-item pages, 20/50 page bounds and 2 MiB HTTP response limit.
- `pkg/broker/alpaca_options_reader_test.go`: mock TLS query, filter,
  pagination, response-size and failure tests.
- `pkg/broker/alpaca_options_fixture.go` and
  `pkg/broker/alpaca_supplied_snapshots.go`: preserve 256 KiB local-input
  limits while sharing the expanded response parser.
- `docs/specs/M25-Options-Chain-Pagination-and-Filters.md`: this specification
  and verification record.

## Verification

On Linux with Go 1.26.1:

- `go test ./cmd/gelt ./pkg/broker` passed using unit tests and local mock HTTP.
- `go test -race ./...` passed.
- `go vet ./...` passed.
- `go build ./...` passed.
- `git diff --check` passed.

The mock HTTPS fixtures verify exact request query filters, `limit=100`,
filtered response validation, the default 20-page and maximum 50-page paths,
invalid-input rejection, JSON shape, complete pagination, and the 2 MiB body
boundary. Fresh independent functional and adversarial reviews of the initial
candidate SHA `3b1aeda3b0bac44a3529f9e7f441f32bada13904` found no blocker or high
findings. The complete final specification and source delta are reviewed again
before PR delivery; exact hosted CI results are reported with that delivery.
