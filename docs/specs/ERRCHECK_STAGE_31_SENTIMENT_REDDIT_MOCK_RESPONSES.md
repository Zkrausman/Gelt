---
type: Specification
title: Errcheck burn-down stage 31 sentiment Reddit mock responses
timestamp: 2026-12-08T00:00:00Z
status: implemented-pending-final-review
execution_enabled: false
---

# Errcheck burn-down stage 31 sentiment Reddit mock responses

## Behavior

`TestRedditProvider_Fetch` now checks JSON encoding for its local mock OAuth
response and checks the write for its synthetic Reddit response. Existing
route, payload, parsing, and bucketing assertions are unchanged.

## Decision and scope

Pinned golangci-lint v2.15.0 on master
`178a263b2a1c54798bbeeca48b1df0abf36a1813` reported the unchecked encode and
write operations. The test's `httptest` loopback design follows the offline
response-mocking precedent in `ERRCHECK_STAGE_10_REDDIT_TESTS.md` and
`TASK_031_Reddit_Ingestion_Engine.md`: responses are served locally to test
parsing without live calls. Its mock token and response are test-only; no
credentials are read. This follows the checked-error rule in `AGENTS.md`
(2026-07-27).

## Verification

The preserved Stage 31 working changes were rebased onto current `master`
`59e41158de6fc676cc773be7c3ba53821c7d34d7`; saved SHA-256 values for the
tracked test edit and untracked specification matched after restore.

Local checks passed (focused tests plus full non-race gates):

- `go test -p 2 ./...`
- `go test -p 2 ./pkg/sentiment -run '^TestRedditProvider_Fetch$' -count=1`
- `go test -p 2 -race ./pkg/sentiment -run '^TestRedditProvider_Fetch$' -count=1`
- `golangci-lint run --new-from-rev=origin/master` (pinned v2.15.0): 0 issues.
- `go vet -p 2 ./...`
- `go build -p 2 ./...`
- `git diff --check`

The standard full package tests, vet and build passed under the transient
resource cap. The ordinary `go test -p 2 ./...` suite includes repository-owned
offline fixture and mock tests; it did not use a real provider or account.

The local `go test -p 2 -race ./...` attempt was interrupted after the
temporary 4 GiB memory/512 MiB swap cgroup reached its swap limit and sustained
memory pressure rose. This is incomplete local evidence, not a passing full
race result. Local `govulncheck ./...` exited 3 on Go 1.26.8 with reachable
standard-library advisories fixed in Go 1.26.11; repository CI uses Go
1.26.11. The earlier uncapped errcheck inventory contained 77 findings on
master `178a263b2a1c54798bbeeca48b1df0abf36a1813`.

Hosted CI passed on code head
`f0a90bda386a7cdc52e6b616db10ff66256c56fe` (run 48360988733): lint,
vulnerability check, build, tests, bounded numerical fuzz targets, and vet.
Independent functional and adversarial reviews of that code head reported no
blocker/high findings. This closeout update requires final exact-head review
and verification before merge.

## Changed files

- `pkg/sentiment/provider_test.go`
- `docs/specs/ERRCHECK_STAGE_31_SENTIMENT_REDDIT_MOCK_RESPONSES.md`
