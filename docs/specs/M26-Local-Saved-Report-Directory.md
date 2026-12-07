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
within the local viewer's strict count schema.

The web dashboard's **Saved CLI reports** route lets a user select a local
directory through the browser's read-only directory picker. It recognizes only
`options-chain.json`, `risk-report.json`, `stress-test.json`, and
`shadow-status.json` at the selected directory's top level. It applies strict
duplicate-key and per-report schemas, validates chain counts, pagination,
feed/filter provenance and missingness, and renders an explicit summary. It
does not traverse nested directories, follow symlinks, upload or alter files,
or make network requests. Browsers without the read-only directory picker do
not receive a broader fallback.

Files have per-type and aggregate byte caps; directory enumeration is bounded.
Oversized, malformed, mismatched, incomplete, or unsafe selections fail closed
without replacing the prior successful view. The mock HTTP test generates a
20-page, 2,000-row M25 JSON report larger than 256 KiB and preserves one row's
missing quote, trade, implied volatility, and Greeks as unavailable rather
than zero.

## Safety boundary

The account command remains a single read-only request to the exact validated
Alpaca paper endpoint. Implementation and verification use injected readers,
local mock HTTP, and synthetic fixtures only; no account credentials or live
provider requests are used. The report-directory page reads local user-selected
files only. No order, strategy, execution, live broker route, remote file
access, dependency, or access/configuration change is introduced.

## Changed files

- `cmd/gelt/paper_account_diagnostic.go` and its tests: sanitized account JSON
  allowlist and validation.
- `pkg/broker/alpaca_paper_account.go` and its tests: strict options approval
  level field decoding.
- `cmd/gelt/shadow_status.go` and its tests: aggregate-only JSON output with
  explicit missingness, simulation provenance, and the report entry bound.
- `pkg/broker/m26_report_fixture_test.go` and
  `pkg/broker/testdata/m26-mock-options-chain.json.fixture`: mock-generated
  large multi-page report fixture.
- `v2/web/lib/report-directory.ts` and its tests: strict bounded parsers and
  local directory loader.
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

- Focused Go command and broker unit tests passed.
- With `GOCACHE=/tmp/gelt-m26-gocache`, `go test -race ./...`, `go vet ./...`,
  and `go build ./...` passed after the origin/master sync and final Go change.
- Focused V2 report-directory tests passed (5 tests).
- Full V2 server tests passed (18); worker/web Vitest passed (2,257 tests,
  28 skipped; 114 files passed and one skipped) with a 10-second per-test
  timeout; script tests passed (59); the import inventory passed (82 upstream
  paths and 599 candidate files). The repository-default 5-second timeout hit
  once under local parallel contention; the same test passed alone.
- `npm run build -w web` passed and emitted `/report-directory`.
- Offline responsive browser acceptance passed using the generated 446,545-byte
  mock M25 report: all four report types, 2,000 rows, missingness, provenance,
  read-only selection, path checks, desktop/mobile layout, and no network calls.
- Independent review and hosted exact-source PR checks are recorded with final
  delivery.

The large M25 JSON fixture was generated and checked entirely through a local
mock TLS server. No Alpaca endpoint or credential was used. Independent
functional and adversarial review dispositions and exact-source CI results are
recorded with PR delivery evidence.
