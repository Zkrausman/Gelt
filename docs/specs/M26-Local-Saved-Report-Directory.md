---
type: Specification
title: M26 sanitized paper account and local saved reports
timestamp: 2026-12-07T00:00:00Z
status: implemented
execution_enabled: false
---

# M26: Sanitized paper account JSON and local saved reports

## Behavior

`gelt paper-account --json` keeps the explicit paper-only account read and
emits exactly six allowlisted fields: `status`, `buying_power`, `equity`,
`cash`, `options_approved_level`, and `paper_endpoint_verified`. The endpoint
verification flag is true only after the existing strict paper-base validation
and successful account response validation. Account identifiers, account
numbers, credentials, currency, and private account flags are omitted. The
ordinary text form remains summary-only.

`gelt shadow-status --json` reports aggregate recorded simulation counts and
known simulated P&L. P&L remains `null` when any value for that status group is
missing; the report labels its basis as `recorded_simulation_only` and does not
include symbols, plan identifiers, journal paths, or account data.
It fails closed above the existing 4,096-entry replay bound so its output stays
within the local viewer's strict count schema. The JSON path opens the journal
through no-follow descriptor-relative path walks, requires a regular file, and
reads at most 16 MiB. It rejects duplicate and noncanonical JSON object keys
and stops at the 4,097th array entry before typed decoding and identity
validation; malformed, partial, oversized, symlinked, special-file, or
over-count journals produce no summary.

The Linux `gelt report-directory --directory ABSOLUTE_PATH --json` scanner
reads only `options-chain.json`, `risk-report.json`, `stress-test.json`, and
`shadow-status.json` from the selected directory's top level. It opens each
path component and report file with `O_NOFOLLOW`, accepts regular files only,
and emits a bounded bundle on stdout. The browser's **Saved CLI reports** route
accepts that bundle as pasted text; it does not use browser filesystem APIs,
upload files, alter reports, or make network requests. It validates the bundle
and each strict report schema, checks chain counts, pagination, feed/filter
provenance and missingness, and renders an explicit summary.

Files have per-type caps of 4 MiB, 1 MiB, 8 MiB, and 1 MiB respectively, a
14 MiB aggregate cap, a 4,096-entry directory cap, and a 32 MiB bundle cap.
Oversized, malformed, mismatched, incomplete, traversing, or symlinked inputs
fail closed. The mock HTTP test generates a 20-page, 2,000-row M25 JSON report
larger than 256 KiB and preserves one row's missing quote, trade, implied
volatility, and Greeks as unavailable rather than zero.

## Safety boundary

The account command remains a single read-only request to the exact validated
Alpaca paper endpoint. Implementation and verification use injected readers,
local mock HTTP, and synthetic fixtures only; no account credentials or live
provider requests are used. The local scanner performs filesystem reads only;
the browser renders user-pasted bundle text and performs no file or network
access. No order, strategy, execution, live broker route, remote file access,
dependency, or access/configuration change is introduced.

## Changed files

- `cmd/gelt/paper_account_diagnostic.go` and its tests: sanitized account JSON
  allowlist and validation.
- `pkg/broker/alpaca_paper_account.go` and its tests: strict options approval
  level field decoding.
- `cmd/gelt/shadow_status.go` and its tests: aggregate-only JSON output with
  explicit missingness, simulation provenance, and bounded byte/entry replay.
- `cmd/gelt/report_directory.go` and its tests plus `pkg/reportdir/`: Linux
  openat/O_NOFOLLOW scanner for bounded local report bundles.
- `pkg/shadow/recorded_status.go` and Linux/non-Linux path helpers/tests:
  bounded no-follow regular-file reader, canonical field and duplicate-key
  rejection, 16 MiB cap, and incremental 4,096-entry guard for sanitized shadow
  status JSON.
- `pkg/broker/m26_report_fixture_test.go` and
  `pkg/broker/testdata/m26-mock-options-chain.json.fixture`: mock-generated
  large multi-page report fixture.
- `v2/web/lib/report-directory.ts` and its tests: strict bounded bundle and
  report parsers.
- `v2/web/components/ReportDirectoryView.tsx`, its CSS, and
  `v2/web/app/report-directory/page.tsx`: responsive read-only report viewer.
- `v2/web/app/page.tsx`: link to the new report viewer.
- `tests/research-browser/report-directory.mjs` and its README section:
  offline responsive browser acceptance.
- `.github/workflows/v2.yml`: run the M26 offline browser acceptance in CI.
- `v2/IMPORT-MANIFEST.json`: account for new local V2 sources.
- `docs/specs/M26-Local-Saved-Report-Directory.md`: this specification and
  delivery record.

## Verification

Recorded checks on the current candidate:

- `/usr/bin/go test -race ./...`, `/usr/bin/go vet ./...`, and
  `/usr/bin/go build ./...` passed with the default Go cache.
- V2 server tests passed (18); full worker/web Vitest passed (2,257 tests,
  28 skipped; 114 files passed and one skipped) with two workers and a
  10-second default timeout; script tests passed (59). One unmodified 20-second
  integration test timed out under the higher-parallel run, then passed alone
  and in the complete two-worker rerun.
- `node scripts/verify-import.mjs` passed after regeneration: 82 upstream paths
  and 599 candidate files. `npm run build` and `npm run test:smoke` passed.
- Offline responsive browser acceptance passed using the generated 446,545-byte
  mock M25 report: all four report types, 2,000 rows, missingness, provenance,
  traversal rejection, desktop/mobile layout, no browser file access, and no
  network calls.
- Independent review and hosted exact-source PR checks are recorded with final
  delivery.

The large M25 JSON fixture was generated and checked entirely through a local
mock TLS server. No Alpaca endpoint or credential was used. Independent
functional and adversarial review dispositions and exact-source CI results are
recorded with PR delivery evidence.
