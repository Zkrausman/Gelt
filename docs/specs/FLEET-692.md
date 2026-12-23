---
ticket: FLEET-692
status: draft
scope: indicative options snapshot collection
evidence: synthetic
tier3_locked: true
route: ROUTE_SHADOW_ONLY
---

# Watch held OCCs for exit quotes

The `collect-options` operator accepts an optional `-watch-file <absolute-path>`.
Omitting it uses the original operator. An empty flag value performs discovery
only. No scheduler, replay policy, entry criteria or order path changes.

## Input and capture boundaries

* Use a private, single-link 0600 UTF-8 file outside repositories, in an
  owner-private directory without symlinks. The file must be nonempty and
  at most 16 KiB. Ignore blank and full-line # comments after trimming.
  Accept at most 64 distinct OCCs before date filtering. Require SPY, QQQ
  or IBIT, a valid YYMMDD, C or P and eight digits with a positive strike.
* Retain the 14–45 UTC calendar day discovery window for all three chains.
  Deduplicate watch symbols, exclude contracts outside 1–45 DTE and remove
  symbols already projected by discovery. For any remainder, use one sorted
  CSV batch at the fixed options snapshots endpoint with feed=indicative.
  The shared request helper can retry the same GET within a 20-second
  context. There is no watch pagination.
* An omitted snapshot or absent/null latestQuote contributes no quote.
  Reject malformed, duplicate, unsolicited, paginated or crossed results.
  No partial publication on failure. The unchanged projection, lexical sort,
  SHA-256 publication and inventory checks apply to the combined record
  (8 MiB per record, at most 256 files and 128 MiB total). Indicative quotes
  cannot establish OPRA coverage, guaranteed fills or successful exits.

## Files and offline checks

- `cmd/gelt-shadow-fleet/main.go` isolates the opt-in CLI grammar before
  legacy parsing. Other operations reject the watch flag.
- `cmd/gelt-shadow-fleet/options.go` validates the watchlist and projects
  the missing contracts before the existing publication step.
- `cmd/gelt-shadow-fleet/options_test.go` uses private synthetic files and
  loopback httptest responses. Cover malformed and unsafe files, duplicate
  and expired symbols, 1 and 13 DTE, discovery overlap, no extra request
  when covered, nil quotes, redaction, sorting and receipt integrity.
- `docs/specs/FLEET-692.md` records the contract. Run
  `go test -race -p 2 ./cmd/gelt-shadow-fleet/... ./test/archcheck/...`.
  Exercise CLI refusals with an empty process environment. Successful
  collection is tested only through the injected test transport.
