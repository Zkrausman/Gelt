---
type: Verification receipt
title: M10 Offline Synthetic Snapshot-to-Journal Integration
timestamp: 2026-12-05T00:00:00Z
---

## Scope

This regression joins the M7 read-only options response parser (#131), M9 pure
synthetic input checks (#133), M4 temporary shadow journal (#128), and M5 fixed
CLI journal replay (#129). It is offline only. The original external 18-case
fixture pack was unavailable; no denied transfer was retried.

The original M7 synthetic snapshot object is shared unchanged. The pure
`DecodeSuppliedOptionSnapshots` entry point uses the existing response parser,
selection and report renderer, accepts a bounded terminal page only, and
exposes exact observed quote lexemes. A missing snapshot, an existing snapshot
without a quote, and an observed zero bid remain distinct. Source, feed
entitlement and freshness are unverified; the feed is caller-declared.

The test-only adapter uses two synthetic option symbols with the same supplied
object. It checks explicit fictional quantities, requires actual supplied
quotes, and converts decimal lexemes to exact integral fictional cents without
rounding. It validates the complete group using M9 and explicit fictional
limits (25 cents, one unit per member, two members) before any append.
Successful records use the existing synthetic placeholder builder and actual
temporary journal seam. They are not fills, trades, or performance evidence.
The two sequential writes are not a claim of transactional or crash atomicity.

## Observed evidence

Two independent journals were written and reopened with the existing reader;
both matched the golden file byte for byte. The existing fixed Linux CLI
reader replayed that same golden file in isolated homes three times without
modification. Three repeated test runs passed.

| Artifact | SHA-256 |
| --- | --- |
| M7 synthetic fixture object | cddc4655f128a3cbf5ccdb7d586ceaf95576115d2d22ce6e56e1942972c44e1e |
| Complete synthetic page | 14ef2bfca92d015e217b173891652106991d6ddf9bf269f82b2338192cea42d1 |
| M10 synthetic journal | 77345c453ead4b81c3355c9fa399ab1009f28d12a6ef84069cb9787260dbcd9d |
| M10 CLI stdout | d690dd1d8b04c723fa01e1757666a3963fdfdf938f48420c0d993fe2bfe01b58 |

Twelve invalid groups reject both fresh and populated temporary journals:
missing second snapshot, missing second quote, crossed second quote,
fractional cent, quote over fictional cap, excessive quantity, mismatched
quantity selection, date boundary, wrong root, duplicate selection, nonterminal
page, and invalid group cap. No files or lock appear in the fresh cases; the
populated cases maintain identical journal bytes and make no replacement calls.
The M5 original replay and corrupt-input refusal remain covered.

## Changed files

- `pkg/broker/alpaca_options_reader.go`: share existing parser selection and
  structured quote observation, without changing network reader output.
- `pkg/broker/alpaca_supplied_snapshots.go`: pure supplied-page reader.
- `pkg/broker/alpaca_options_reader_test.go`,
  `pkg/broker/alpaca_supplied_snapshots_test.go`, and
  `pkg/broker/testdata/m7-synthetic-option-snapshot.json.fixture`: shared
  fixture, parser parity and rejection coverage.
- `pkg/shadow/offline_option_fixture_test.go`,
  `pkg/shadow/offline_snapshot_integration_test.go`, and
  `pkg/shadow/testdata/m10-synthetic-shadow-journal.json.fixture`: test-only
  adapter, journal replay and no-write rejection coverage.
- `cmd/gelt/shadow_fixture_smoke_linux_test.go`: reuse the existing fixed
  isolated reader smoke test for the M10 golden journal.
- This report.

## Verification

Go 1.26.1 focused broker/shadow regression and three repeated runs of the
M10 shadow and Linux CLI replay tests passed. The original M5 smoke and
corrupt-input cases passed in the same repeated runs.
Full Go 1.26.1 race tests, vet and build each exited successfully.

## Unverified boundaries and next gap

This is a staged integration regression linked by exact golden bytes, not a
runtime orchestration pipeline. No provider request, account access,
credentials, trading eligibility, execution, order operation, or production
journal mutation was tested. M9 has no runtime consumer. The next distinct
human-facing gap is an offline supplied-snapshot JSON diagnostic CLI that
accepts an explicit file, symbols and declared feed, invokes the bounded pure
parser, and displays observation versus unknown without network or journal
writes. That CLI is not implemented by M10.
