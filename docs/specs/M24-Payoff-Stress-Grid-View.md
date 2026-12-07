---
type: Specification
title: M24 read-only payoff and stress-test grid view
timestamp: 2026-12-07T00:00:00Z
status: implemented
execution_enabled: false
---

# M24: read-only payoff and stress-test grid view

## Goal and scope

Add a responsive, read-only V2 view for explicitly selected local JSON output
from M22 (`pricing.ExpirationPayoff` or `pricing.StructureAnalysis`) and M23
(`risk.OptionStressReport`, including the JSON emitted by `gelt stress-test`).
The page displays the supplied payoff limits, break-even regions, model value
and Greeks, M23 reference valuation, each recorded scenario, coverage,
unavailable reasons, and descriptive IV diagnostics.

M24 reads the selected files in the browser. It does not rerun M22/M23,
recalculate a value, fetch a chain or market data, verify source authenticity,
select or recommend a strategy, or connect to an account, decision, or
execution path. No report is selected by default. No dependency is added.

## Output and validation contract

M22 files are capped at 1 MiB and M23 reports at 8 MiB, matching the M23 CLI
output bound. Both are decoded as fatal UTF-8. Parsing rejects duplicate JSON
keys, trailing JSON, nonfinite or malformed values,
unknown or omitted fields, inconsistent M23 coverage, duplicate scenarios,
scenario ordering errors, and mismatched reference/scenario arithmetic. M22
supports either the exact Go JSON shape for `ExpirationPayoff` or
`StructureAnalysis`; M23 accepts the exact marshaled `OptionStressReport`
shape. All data remains local to the selected browser tab.

Unbounded `PayoffLimit` values render as unbounded and ignore their finite
placeholder. Finite maximum profit and maximum loss retain their signed output
values. Break-even regions include isolated spot values, finite intervals, and
upper-unbounded intervals. M22 structure Greeks remain unavailable when the
serialized pointer is null.

The M23 reference and scenario cells retain model-value status, net Greeks,
coverage counts, missing position IDs, and fixed unavailable reasons. A null
is shown as unavailable; the page does not replace it with zero. The grid keeps
the report's scenario order. Skew and term-structure summaries retain their
recorded statuses and null slopes.

## Units and provenance

M22 payoff and model value use caller quote × signed quantity × explicit
multiplier units. The M22 output does not carry underlying, currency,
expiration, source, or shared market assumptions; the page states this
limitation and marks origin and completeness unverified. M22 Greeks are
position-scaled: delta and gamma are shown per underlying unit and squared
underlying unit; theta per model year; vega and rho per absolute 1.0 change.

M23 provides its caller-supplied underlying label, as-of timestamp, reference
spot, position count, and `caller_supplied_unverified` basis. Values use the
caller quote units and explicit position multiplier. Delta/gamma are per
underlying unit; theta per model year; vega/rho per absolute 1.0 change. IV
diagnostics use the producer's annualized decimal IV input domain `[0.01, 5]`;
axes use annualized decimal IV, additive decimal IV shocks, and elapsed
24-hour decay days. IV skew slope is decimal IV per unit log-moneyness; term
slope is decimal IV per ACT/365 year. Currency is not inferred.

## Responsive and browser behavior

The `/payoff-stress` page is linked from workspace navigation and supporting
records. The stress grid and diagnostics use labeled, keyboard-scrollable
horizontal table regions on narrow screens; the document itself must not
overflow horizontally. Browser acceptance checks desktop and 375-pixel mobile
layouts, file selection and clearing, unbounded payoff, unavailable Greeks,
partial scenario coverage, missing IDs, diagnostics, malformed replacement,
and absence of external, API, account, or provider requests. Browser fixtures
are synthetic test data only.

## Changed files

- `v2/web/lib/payoff-stress.ts`: bounded strict output parser and report types.
- `v2/web/lib/payoff-stress.test.ts`: M22/M23 valid, malformed, unbounded,
  missing-data, coverage, duplicate-key and resource-limit tests.
- `v2/web/lib/backtest-risk.ts`: optional per-file byte cap for offline local
  reads, allowing the M23 CLI's bounded report output.
- `v2/web/components/PayoffStressView.tsx`: local-file view for payoff,
  reference/scenario valuations, provenance, units, coverage and diagnostics.
- `v2/web/app/payoff-stress/page.tsx`: route metadata and page entry.
- `v2/web/app/page.tsx`, `v2/web/components/WorkspaceNavigation.tsx`:
  supporting-record and navigation links.
- `v2/web/app/globals.css`: responsive payoff, diagnostics and scenario-grid
  styling with scroll-contained tables.
- `v2/web/lib/workspace-navigation.test.ts`, `v2/web/lib/gelt-home.test.ts`:
  navigation and home regression coverage.
- `v2/web/lib/backtest-risk.test.ts`: type the intentionally malformed M20
  fixture as the public report contract so strict web typechecking succeeds.
- `tests/research-browser/payoff-stress.mjs`: isolated browser acceptance with
  synthetic M22/M23 fixtures and no-network assertions.
- `.github/workflows/v2.yml`: exact-source browser acceptance and screenshot
  artifact retention.
- `v2/IMPORT-MANIFEST.json`: hashes and records for the M24 V2 route and
  modified import-baseline files, required by the repository import audit.
- `docs/specs/M24-Payoff-Stress-Grid-View.md`: this specification and delivery
  record.

## Verification and review

Local verification completed on the reviewed source:

- V2 worker/web suite with Node 22 and bounded workers: 113 test files passed,
  1 skipped; 2,252 tests passed, 28 skipped.
- Focused M24, local-file parser, navigation, and home regressions: 59 passed.
- Repository V2 script tests: 59 passed; TypeScript check and production build
  passed, including `/payoff-stress`.
- V2 offline smoke passed for protected owner bootstrap, offline built services,
  disabled execution boundaries, interruption, and occupied-port cleanup.
- M24 browser acceptance passed on desktop and 375-pixel mobile with file load,
  provenance, units, unbounded/missing states, diagnostics, clear/error states,
  and no network/API calls.
- V2 import inventory passed with 82 upstream paths and 594 candidate files.
- Go 1.26.1 `go build ./...`, `go test -race ./...`, and `go vet ./...` passed.
- `git diff --check` passed.

The first default-parallelism V2 suite attempts each hit the same unrelated
five-second timeout in the long-running worker cancellation-settlement test.
That case passed in isolation; the complete worker/web suite passed with one to
two workers as recorded above. No M24 code was implicated.

First delta review changed the M22 null-Greek explanation to report only that
values are unavailable, without inferring a reason. This delivery later widened
the producer's IV domain to `[0.01, 5]`; the UI parser and tests now use the same
inclusive ceiling, while additive scenario IV shifts remain bounded to `[-1, 1]`.
The mobile browser fixture also exercises the maximum accepted underlying-label
length to verify wrapping. Fresh independent functional and adversarial reviews
found no actionable defects on reviewed head
`27188e70168d33450997aaf4200c2314eb9d5f1a`. Exact-head hosted CI passed on
that same commit in [Gelt Continuous Integration run 47863542995](https://github.com/Zkrausman/Gelt/actions/runs/47863542995)
and [V2 offline foundation run 47863542865](https://github.com/Zkrausman/Gelt/actions/runs/47863542865).
No test or review result establishes source authenticity, model adequacy,
profitability, or suitability for a live system.

## Delivery record

[PR #152](https://github.com/Zkrausman/Gelt/pull/152) merged after both
required exact-head workflows passed. Reviewed head:
`27188e70168d33450997aaf4200c2314eb9d5f1a`. Merge SHA:
`9b4021a6bdc12cc0343f8d106c3533a403eeeab0`. Local `master` was fast-forwarded
to `origin/master` at that SHA and verified clean.
