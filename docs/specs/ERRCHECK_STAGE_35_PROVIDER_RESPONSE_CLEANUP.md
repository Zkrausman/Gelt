---
type: Specification
title: Errcheck burn-down stage 35 data response cleanup
timestamp: 2026-12-09T00:00:00Z
status: implemented-pending-review
execution_enabled: false
---

# Errcheck burn-down stage 35 data response cleanup

## Behavior

Reddit authentication, Reddit post-fetch, and X search HTTP response bodies
are now closed with errors checked and logged through `slog.Warn`. Request,
authentication, response parsing, and returned data behavior are unchanged.

## Decision and scope

This batch closes three errcheck findings in `pkg/data/reddit.go` and
`pkg/data/x_api.go`. Tests use local `httptest` servers and synthetic
credentials; no external provider request is made by the focused checks.

## Verification

Passed:

- `go test -p 2 ./pkg/data -run '^(TestRedditClient_FetchSubreddit|TestXClient_SearchRecent)$' -count=1`
- `golangci-lint run --enable-only errcheck ./pkg/data`: 0 issues.
- `git diff --check`

The focused tests use only local `httptest` servers. Exact-head hosted CI and
independent review are required before merge.

## Changed files

- `pkg/data/reddit.go`
- `pkg/data/x_api.go`
- `docs/specs/ERRCHECK_STAGE_35_PROVIDER_RESPONSE_CLEANUP.md`
