---
ticket: FLEET-881
issue: https://github.com/Zkrausman/Gelt/issues/766
base: de48c29c61529848103dbdd9fc4e93d7b6047425
evidence: synthetic
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
holdout_materialized: false
---

# Offline Batch 21 vintage verification

`go run ./cmd/gelt-books-fixture --verify-vintage-bundle ./normalized.json`
reads one explicitly supplied local file. Success writes one deterministic
JSON line. A rejected bundle exits nonzero with a diagnostic and no
partial summary. There is no discovery, retrieval, scoring or activation.
The receipt says `SUPPLIED_UNVERIFIED`. It checks consistency of supplied
clocks and values and cannot authenticate a publication or source.

## Input

Use the [normalized ingestion output](FLEET-720.md) with the
[standard-contract fields](FLEET-867.md). Provide one UTF-8 JSON object
at most 8 MiB, closed at every level. Duplicate keys, case aliases,
unknown fields, nulls, trailing values and wrong types fail. Both
`cutoff_utc` equal to `"2025-09-11T00:00:00Z"` and Boolean
`holdout_materialized` equal to false are mandatory. Both release arrays
must be nonempty. The optional opens panels must appear together.

The observation and knowledge clocks use the names already emitted by
`research/datalake/vintage_ingest.py`. Each series must arrive in strictly
increasing order on **both** clocks. Dates use YYYY-MM-DD. Instants use
UTC Z, seconds and optionally one to six fractional digits. All clocks
and opens must be strictly before the exclusive cutoff.

| Array | Required row fields and rules |
| --- | --- |
| `cftc` | `market` BTC, `trader_class` leveraged_money, `release_kind` initial, string `contract_code` "133741" and string `contract_size_btc` "5" on every row. `report_date` is the observation. `published_utc` is the known instant, on a later UTC date and never a midnight placeholder. `long`, `short`, `open_interest` are canonical unsigned integers or digit strings up to 18 digits. Each side must be at most positive open interest. |
| `cpi` | `series_id` CPIAUCNS, `release_kind` initial, `date` the first of the observation month, `realtime_start` the actual release date during the following month, `value` a positive decimal string. A date-only release is usable starting the following UTC day. |
| `btc_opens` | `open_utc` at consecutive UTC midnights and positive decimal string `BTC`. |
| `etf_opens` | `open_utc` on increasing weekdays at 13:30 or 14:30 UTC, at most four calendar days apart, and positive decimal strings `GLD` and `XLE`. |

Prices and CPI levels allow up to 16 digits on each side of the decimal
point, no exponent or redundant leading zeros. Each supplied open panel
requires 2–10,000 rows. These are clock-shape checks, not calendar or
completeness guarantees. A Micro contract (133742), mixed code or wrong
size rejects the entire input. No rows are dropped or reordered.

The Linux reader checks the absolute path including the working directory
for relative names. It refuses sealed-holdout markers, traversal, lake and
catalog directories, compact or separated cutoff-and-later dates,
symbolic links, multiply linked files and nonregular files.

## Output

`gelt.vintage.coverage.v1` reports policy, contract identity and minimum
release lags in UTC calendar days. The ordered `quarters` array covers
the union of observed, published and open quarters. Counts distinguish
reference periods from releases. Last published net share
`(long - short) / open_interest` and CPI are exact strings, including
fractions for recurring ratios. They belong to the publication quarter.

For each open, count whether **any** eligible prior report or first print
exists. BTC requires a strictly earlier publication instant. ETF requires
a strictly earlier release date. The last aligned value in a quarter can
differ from its last publication and can come from an earlier quarter.
Absent values are omitted and absent counts are zero. Coverage does not
assert freshness, sufficient trading history or signal eligibility.

## Files and evidence

- `pkg/macro/vintage_bundle.go` and `vintage_bundle_test.go` implement and
  exercise the bounded parser, exact arithmetic and quarterly alignment.
- `cmd/gelt-books-fixture/vintage_linux.go` and `vintage_linux_test.go`
  handle local input and pin the complete JSON output.
- `cmd/gelt-books-fixture/main_linux.go` and `main_linux_test.go` dispatch
  the isolated mode and verify real process exits.
- `docs/specs/FLEET-881.md` records the contract and synthetic evidence.

The Go 1.26.12 focused run
`go test -race -p 2 -count=1 -run '^TestVintage' ./pkg/macro ./cmd/gelt-books-fixture`
passed in 1.158s and 2.071s respectively. The synthetic CLI golden
case in `vintage_linux_test.go` returns `2024-Q1`, one report, one CPI
print, minimum lags of 3 and 42 days, net share `"-0.2"` and CPI `"302.1"`.

The built CLI also consumed the invented
`research.datalake.test_vintage_eval_cli.fixture()` encoded by
`research.factory.ledger.encode`. Two runs per variant produced identical
bytes. The full fixture covered eight quarters, two CFTC releases, 16 CPI
prints, 128 BTC opens and 92 ETF opens. Removing both optional panels
left six quarters and the same release counts.

`go test -race -p 2 ./pkg/macro/... ./cmd/gelt-books-fixture/... ./test/archcheck/...`
passed (1.232s, 50.689s and 6.489s for the complete packages).
Scoped vet and golangci-lint new-findings checks passed.
