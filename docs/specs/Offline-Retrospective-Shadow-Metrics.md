---
type: Specification
title: M14 retrospective shadow journal metrics
timestamp: 2026-12-06T00:00:00Z
status: implementation-candidate
execution_enabled: false
---

`gelt shadow-metrics JOURNAL.json` accepts an explicitly supplied local regular
file on Linux (maximum 8 MiB, 4096 rows). It shares the existing #135 journal
JSON and identity validation, without opening a default journal, migration,
locks, writes, provider/account requests or operational authority.

The report reflects simulated journal values only. Each row displays the
explicitly stored nonnegative `slippage_usd` when the row includes positive
quantity, entry price, market price, fill price, and an entry timestamp; CLOSED
rows additionally require a positive exit price and nonpreceding exit time.
Absent/null, negative or incomplete simulated-fill observations are `N/A`.
Legacy fixture placeholder zeros are not observations; valid recorded zeros
are retained. The row sum is available only when all rows support the metric
and the legacy float64 sum is finite. It is not an economic package total,
observed broker slippage, fee, recommendation or account attribution.

Brain R8 `knowledge/wiki/options-journal-metrics.md` distinguishes benchmark
and fill provenance, comparable marked-equity/cashflow series, and pre/post
account capacity evidence. This V1 journal does not carry those latter series
or comparable snapshots; **marked-equity drawdown and observed buying-power
reduction remain N/A**. No realized-only or peak-price proxy is substituted,
no reservation amount is treated as buying power, and no source, execution or
market authenticity is asserted.

Changed files: `cmd/gelt/main.go`, `cmd/gelt/offline_help.go`,
`cmd/gelt/shadow_metrics.go`, `cmd/gelt/shadow_metrics_test.go`,
`pkg/shadow/shadow.go`, `pkg/shadow/recorded_status.go`,
`pkg/shadow/recorded_metrics_test.go`, and this specification.

Synthetic tests verify supported and unavailable fields, legacy fixtures, shared
reader agreement, row counts and overflow, malformed journals, resource bounds,
static help, and unchanged input bytes/no side effects. No provider validation.

On Linux with Go 1.26.1, focused `TestShadowMetrics`, `TestRecordedMetrics`
and retained `TestShadowStatus` tests, `go build ./...`, `go vet ./...`,
`go test -race ./...` (CLI 55.436s, shadow 8.723s) and `git diff --check`
passed. Fresh compiled CLI smoke under an isolated HOME and empty inherited
environment read the local M10 synthetic fixture: two recorded rows, zero
supported slippage observations, all three metric summaries `N/A`, and
static help exit zero. Candidate awaits independent review.
