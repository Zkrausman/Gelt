---
type: Verification receipt
title: M5 offline synthetic shadow journal reader smoke
timestamp: 2026-12-05T00:00:00Z
status: offline-test-only-candidate
execution_enabled: false
---

## Source and scope

M4 ([PR #128](https://github.com/Zkrausman/Gelt/pull/128)) already exercises
fixture-local input checking, temporary journal append and fresh Store
reopen. The remaining nonredundant seam is the real V1 CLI journal-reader
dispatch and its presentation/refusal behavior. This M5 candidate changes
only tests, a test fixture and this receipt. No production code changes.

The existing plain `shadow` branch of `cmd/gelt/main.go` calls
`shadow.DefaultStore().GetPerformance("")`, renders a journal-derived
paper leaderboard, and returns a nonzero exit on an untrusted journal.
The reader does not select a broker route. It is not a generally
side-effect-free file reader: DefaultStore can create directories and migrate
legacy files, and GetPerformance obtains a journal lock and may latch invalid
journal state. Accordingly, this test invokes the fixed dispatch only in
a separate test child with a private temporary HOME, cwd and an explicit
environment allowlist, fixed helper argument and a synthetic-directory marker. It never supplies daemon, ensemble, screener,
rebaseline or other operational arguments, and never reads the real user
journal, credentials or account configuration. No installed binary or
operational CLI invocation is claimed.

## Reproducible test receipt

From the checkout root using Go 1.26.1 on Linux:

```sh
go test ./pkg/shadow -run '^TestOfflineOptionFixtureValidationAndJournal$' -count=1
go test -v ./cmd/gelt -run '^TestOfflineShadowFixtureCLI(Smoke|RejectsCorruptJournal)$' -count=3
```

The committed 2,461-byte fixture
`pkg/shadow/testdata/m4-synthetic-shadow-journal.json.fixture` is byte-compared
to the two actual M4 test journals before it is consumed by the M5 tests.
Its four CLOSED records contain only M4 placeholder values and stable
identities/timestamps. The JSON file is a test artifact, not a provider
response, source quote, modeled fill or performance claim.

Observed successful replay receipt (three repetitions of the smoke test,
three child reads each across two fresh homes, all exit 0, empty stderr):

| Evidence | Value |
| --- | --- |
| Fixture SHA-256 | `1414a64d14dd9470b0972ac481b7cd9a508960b7f8aa9745dfcc81016fa8fc34` |
| Exact CLI stdout SHA-256 | `6a54f477b9fcccb2a79b2fc84eb11e05a42a8e6338b644bd4f22bbea13df5817` |
| Presented record row | SYNTHETIC-FIXTURE-ONLY, PAPER, 4 CLOSED, zero-value placeholder metrics |
| Disclosure | Journal-derived, not live |
| Journal bytes | Unchanged on every read; no capital-state or rebaseline-intent sidecar |

Observed malformed fixture receipt (three repetitions, each exit 1,
empty stderr): the two-byte input `[{` has SHA-256
`8b351adb56355ffc40a4986ab30267eecae89710c63d09cba764a35adfda3ef5`.
The CLI reports a shadow-performance load error, does not print the
leaderboard, and preserves the input bytes with no capital-state or
rebaseline-intent sidecar.

These hashes are measured test artifacts from the focused runs, not metrics
or a commitment that unrelated future presentation text will stay unchanged.
Expected row contents and repeat-to-repeat byte equality are separately
asserted. No synthetic values are injected into operational telemetry.

## Observed versus unverified stages

| Stage | Disposition |
| --- | --- |
| M4 locally authored fixture admission/rejection into a temporary journal | Observed, test-only; original 18-case ZIP remains unavailable. |
| Golden fixture matches M4 persistence and reopen bytes | Observed. |
| Actual plain CLI dispatch, journal parse/integrity reader and presentation | Observed in the fixed isolated test child. |
| Three replay outputs identical, no mutation of journal content | Observed. |
| Malformed journal refusal and nonzero exit | Observed. |
| Production option input validation, explicit effective paper-only configuration, runtime MCP/provider transport and permissions | Unverified. |
| Real account identity, entitlement, observed quote or execution truth | Unverified; no account or provider call. |
| Operational shadow session, actual fill/fee accounting, promotion, orders or live readiness | Unverified and outside scope. |

Remaining M5 prerequisites for any broader operational claim are the
original fixture provenance or explicit acceptance of replacement coverage,
a reviewed production input boundary (M4 validations are test-only),
independent evidence of effective configuration, account separation and
allowed capabilities, and separate owner authorization and review of any
operational validation. No such authorization, implementation or behavior is
inferred from this smoke receipt.

## Changed files and verification

- `pkg/shadow/offline_option_fixture_test.go`: bind the actual M4 two-run
  persistence output to the retained golden fixture.
- `pkg/shadow/testdata/m4-synthetic-shadow-journal.json.fixture`: exact synthetic
  serialized records consumed by both tests.
- `cmd/gelt/shadow_fixture_smoke_linux_test.go`: actual fixed CLI dispatch and
  deterministic read/refusal regression in isolated child processes.
- This receipt.

Go 1.26.1 Linux: focused replay/refusal tests (three repetitions), M4
fixture comparison, race-enabled Go tests, vet and compilation passed.
Exact-head independent review and the broader release gates remain separate.
