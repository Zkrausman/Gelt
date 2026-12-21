---
id: STAGE-2A-WIRE-SAFETY
title: Stage 2a wire safety, observerstyle decoupling, CI preservation, and purge approvals
status: complete
date: 2026-12-21
---

## Scope
Pre-authorized Stage 2a preparation ahead of Stage 2b dead-tree removal (`v2/`, `v2.yml`, 14 unreferenced `cmd/*`, stale `docs/specs/*`). Zero changes to live `gelt-brk150.service`, broker execution, or `go.mod`.

## Changed Files
- `cmd/gelt-attended/Observer.module.css`, `cmd/gelt-attended/main_linux.go`: embedded CSS directly, removing `gelt/v2/web/components` import.
- `internal/money/wire_decimal.go`, `internal/money/wire_decimal_test.go`, `testdata/wire_contracts.json`: base-10 `WireDecimal` DTO (rejects `"50/3"` on JSON wire) + shared golden vectors.
- `pkg/notify/router.go`, `pkg/notify/router_test.go`: removed greedy `[0-9]{8,}` redaction regex; kept credential/URL/UUID/token patterns verified against `testdata/wire_contracts.json`.
- `.github/workflows/ci.yml`: added `research-python` job (Go `1.26.12` + Python `3.12.14` + `datalake`/`intake`/`stats` + `paper2agent`).
- `scripts/diff_guard.py`: added `wire-decimal` guard for `pkg/server/` and `pkg/notify/`.
- `AGENTS.md`: added `GOFLAGS=-buildvcs=false`, disk `GOTMPDIR`, and host builder cap (`<=3` Go + `1` Py/MC).
- `.github/diff-approvals`: 199 SHA-pinned deletion approvals strictly for Stage 2b `v2/` and 14 unreferenced `cmd/*` test files.

## Evidence
- `GOFLAGS=-buildvcs=false GOTMPDIR=$HOME/.cache/gotmp go test -p 2 -count=1 ./internal/money/... ./pkg/notify/... ./cmd/gelt-attended/...`: PASS.
- `python3 scripts/test_diff_guard.py`: 7/7 PASS.
- Hosted CI on `4b496c0`: `diff-guard`, `build-and-test`, `research-python` all `SUCCESS`.
