---
type: Specification
title: Errcheck burn-down stage 40 CLI and notification errors
timestamp: 2026-12-09T00:00:00Z
status: implemented-pending-review
execution_enabled: false
---

# Errcheck burn-down stage 40 CLI and notification errors

## Behavior

Paper credential files are rejected if close fails, and credentials are cleared
before returning. Dashboard browser launch failures and webhook response-body
close failures are reported through structured logging.

## Decision and scope

This batch addresses three ignored errors in `cmd/gelt/options_chain_lookup.go`,
`cmd/gelt/main.go`, and `pkg/notify/notify.go`. The focused CLI tests use only
synthetic paper configuration and injected readers; notification tests use
local HTTP servers or custom transports. No browser is launched during tests,
and no provider, broker, order, or strategy-runner operation is performed.

## Verification

Passed focused checks:

- `go test -p 2 ./cmd/gelt -run '^TestOptionsChainLookup' -count=1`
- `go test -p 2 ./pkg/notify -count=1`
- `golangci-lint run --enable-only errcheck --new-from-rev=origin/master ./cmd/gelt ./pkg/notify` (0 new issues)
- `golangci-lint run --enable-only errcheck ./pkg/notify` (0 issues)
- `git diff --check`

The `cmd/gelt` package still has one unrelated pre-existing errcheck finding
for `DiscordBot.Stop` in the daemon/shadow setup; it is outside this diff and
the owner-protected path. Exact-head hosted CI and independent review are
required before merge.

## Changed files

- `cmd/gelt/options_chain_lookup.go`
- `cmd/gelt/main.go`
- `pkg/notify/notify.go`
- `docs/specs/ERRCHECK_STAGE_40_CLI_NOTIFY_ERRORS.md`
