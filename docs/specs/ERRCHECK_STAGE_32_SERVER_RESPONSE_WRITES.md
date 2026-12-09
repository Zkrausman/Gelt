---
type: Specification
title: Errcheck burn-down stage 32 server response writes
timestamp: 2026-12-09T00:00:00Z
status: implemented-pending-review
execution_enabled: false
---

# Errcheck burn-down stage 32 server response writes

## Behavior

Telemetry metrics, health, regime, risk and shadow JSON encoding failures and
static theme response write failures are now logged with `slog.Warn`. The HTTP
handlers retain their existing status codes, response payloads, and routing
behavior.

## Decision and scope

This batch closes seven errcheck findings in `pkg/server/metrics.go`,
`pkg/server/server.go`, and `pkg/server/static.go`. A failed response write
cannot be recovered after the HTTP response begins, so the handler records the
failure in structured logs. The risk endpoint retains its existing telemetry
behavior; no broker implementation, order, or strategy execution path changed.

## Verification

Passed:

- `go test -p 2 ./pkg/server -run '^(TestTelemetryServer|TestNewTelemetryServer_MetricSymbol)$' -count=1`
- `golangci-lint run --new-from-rev=origin/master`: 0 new findings.
- `git diff --check`

Exact-head hosted CI and final independent reviews are pending.

## Changed files

- `pkg/server/metrics.go`
- `pkg/server/server.go`
- `pkg/server/static.go`
- `docs/specs/ERRCHECK_STAGE_32_SERVER_RESPONSE_WRITES.md`
