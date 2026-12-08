---
type: implementation specification
title: Errcheck Stage 7 — Cache Test Database Cleanup
date: 2026-12-08
status: implemented
---

# Errcheck Stage 7 — Cache Test Database Cleanup

## Purpose

Check cleanup failures for the in-memory SQLite databases used by
`pkg/data/cache_test.go`. Register checked cleanup immediately after opening
the database so it also runs when schema setup fails.

## Scope and constraints

- Test-only change in `pkg/data/cache_test.go`; cache production behavior,
  fixtures, external calls, dependencies, lint configuration, and telemetry are
  unchanged.
- Centralize database cleanup in `setupTestDB`, which owns each returned test
  database. `t.Cleanup` reports a failed `sql.DB.Close` with `t.Errorf`.
- Preserve existing in-memory SQLite schema and mock/cache assertions.

## Decisions and source context

- `docs/specs/zar-7-caching-registry.md` (undated) records that the cache tests
  use in-memory SQLite and mocked providers for cache miss, hit, and staleness
  coverage. This change preserves those tests and their offline fixtures.
- `docs/specs/Go-Static-Analysis-and-Vulnerability-Checks.md` records the
  repository's errcheck policy and prior lint cleanup stages. This cleanup
  follows that existing policy; it does not change linter settings or supersede
  a product decision.
- No design decision or feature behavior changed.

## Changed files

- `pkg/data/cache_test.go`
- `docs/specs/ERRCHECK_STAGE_7_CACHE_TESTS.md`

## Verification evidence

On implementation branch `codex/lint-next-errcheck`, based on
`origin/master` at `f44127ab3a8b8c0d289dfdd594b64f866cae5b49`:

- `go test ./pkg/data` — passed.
- `go test ./...` — passed.
- `go test -race ./...` — passed.
- `go build ./...` — passed.
- `go vet ./...` — passed.
- `golangci-lint run --new-from-rev=origin/master` — passed, 0 new findings.
- Full uncapped errcheck-only scan with golangci-lint v2.15.0 — 148 findings,
  down from 152 at base (4 fewer). No findings remain in
  `pkg/data/cache_test.go`.
- Full default `golangci-lint run` — exits 1 on the existing capped 110
  findings (50 errcheck, 25 exhaustive, 35 gosec).
- Local govulncheck v1.10.0 on Go 1.26.8 exits 3 with reachable standard-library
  findings fixed in Go 1.26.11; exact Go 1.26.11 CI remains authoritative.
- `git diff --check` — passed.
- Initial independent and adversarial reviews found no blocker/high findings.
  Fresh complete final review, post-review verification, exact-head CI, and
  exact-master CI are pending closeout.

## Evidence gaps and supersession

The historical caching spec describes the intended offline/mock test setup but
does not establish production cache data provenance. This change adds no cache
results or external data and makes no claim about production data freshness.
