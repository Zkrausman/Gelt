---
ticket: FLEET-923
issue: https://github.com/Zkrausman/Gelt/issues/853
base: ddf3e0ec3437227a06bd7ba32a0342f5fa66d373
scope: Tier 1 offline CSV structure and provenance
evidence: synthetic
tier3_locked: true
---

# Vintage CSV provenance

Pipe one CSV into `gelt-qualify -audit-vintage-csv`. The command reads
only stdin and writes one deterministic JSON line. There are no file,
provider or schema options. Use an invented example from the checkout root.

```sh
printf 'a,b,c\r\n1,"p\r\nq",tail\r\n' | gelt-qualify -audit-vintage-csv
```

A complete receipt uses schema `gelt.vintage.csv.v1` and
`tier3_locked: true`. The source length and lowercase SHA-256 cover
every original byte, including blank lines and any suffix after a bad
record. The receipt contains no headers, field values, input paths or
free-form parser messages. Acceptance checks CSV structure only.
Release dates, vintage identity, economic meaning and eligibility for
a historical replay require separate checks.

## Coordinates

The first nonblank record establishes the field count and appears in
`records` like every other record. Each `[byte_start, byte_end)` uses
zero-based offsets into the original input. Include the entire LF or
CRLF terminator when present. Skip empty physical lines between records
without trimming spaces or removing blank lines inside quoted fields.
The example above yields [0, 7) and [7, 22). The second record starts
its fields at (2, 1), (2, 3) and (3, 4).

Each `fields` entry gives the one-based physical `line` and one-based
byte `column` of the field start, including an opening quote. Count
UTF-8 bytes. Use `encoding/csv.Reader.InputOffset` around each read and
capture `FieldPos` before reading another record. Decoded field lengths
cannot reconstruct original CRLF, escaped quote or delimiter offsets.

## Refusals and exit status

- Exit 0 means `accepted: true` for a nonempty, rectangular CSV.
- Exit 1 means `accepted: false`. An empty or blank-only source gives
  `EMPTY_CSV` with an empty record array. Otherwise the last record is
  the first refusal. Earlier records remain in the receipt. A field
  count mismatch gives `FIELD_COUNT` and all actual field starts.
  `error_at` follows the standard parser's record-start diagnostic.
- `INVALID_QUOTE` includes the strict parser's `error_at` and the bytes
  it consumed through the offending physical line or EOF. For this
  refusal alone, a second reader with relaxed quoting locates the bad
  field's start within that span. It cannot validate the row or resume
  ingestion. No invented positions for missing fields.
- Exit 2 indicates an invalid invocation, an incomplete read or a write
  failure. Discard any partial output. The CLI buffers the source and
  receipt in memory. It never accepts a truncated prefix.

## Files and verification

- `pkg/data/vintage_csv_receipt.go` and `vintage_csv_receipt_test.go`
  implement the receipt and pin original slices, digests, positions,
  skipped lines, long fields, malformed quotes and row width errors.
- `cmd/gelt-qualify/main.go` selects the audit only in first position.
  `vintage_csv_cmd.go` and `vintage_csv_cmd_test.go` cover stdin,
  JSON, actual process exits, deterministic output and redaction.
- This spec defines the offline contract. No data downloads, holdout
  inputs, credentials, orders, new dependencies or activation.

The initial focused synthetic tests passed in 0.010 seconds for `pkg/data` and
0.101 seconds for `cmd/gelt-qualify`. The mixed CRLF and UTF-8 fixture
is 44 bytes. Its multiline record spans [19, 38), with the third field
at (5, 8). The bare quote fixture refuses [9, 31), locating the field
at (4, 4) and the bad quote at (4, 7).

Review of `d12a5492` identified a valid 8,388,609-byte single-field CSV
that exited 2 without coordinates. Remove the arbitrary input cap.
The regression requires the full [0, 8388609) span and (1, 1) position.
Run ordinary and race tests for both packages and the committed diff
guard before publication.
