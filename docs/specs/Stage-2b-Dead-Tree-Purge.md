---
id: STAGE-2B-1-DEAD-CMDS
title: Stage 2b-1 removal of 12 unreferenced cmd/* binaries and v2.yml
status: complete
date: 2026-12-21
---

## Scope
Pre-authorized Stage 2b-1 cleanup (Decision #2; git history is the archive). Split under 300 files so `golangci-lint-action` evaluates `only-new-issues` cleanly without GitHub's 300-file diff API fallback.

## Kept `cmd/*` Binaries (8 total — Mechanically Verified)
- `cmd/gelt-attended` — live `gelt-brk150.service` ExecStart (`--headless-brk150`)
- `cmd/gelt-btc-paper` — `cmd/gelt-btc-paper/AGENTS.md` + `ci.yml`
- `cmd/gelt-openai-costs` — `ci.yml`
- `cmd/gelt-shadow-fleet` — canonical Wave 1/3 shadow daemon
- `cmd/gelt-execsim` — Wave 2 execution simulator
- `cmd/gelt-lifecycle` — Wave 2 lifecycle & allocator engine
- `cmd/gelt-qualify` — invoked by `research/intake/batch.py` + `pkg/backtest/benchmark519/evidence.py` (restored per Codex review!)
- `cmd/gelt-books-fixture` — invoked by `pkg/backtest/benchmark519/evidence.py` (restored per Codex review!)

## Removed in Stage 2b-1 (132 files total)
- `.github/workflows/v2.yml` (`research/paper2agent` CI already moved to `ci.yml` in `#356`)
- 12 unreferenced `cmd/*` binaries (`black-scholes-demo`, `gelt`, `gelt-ai-smoke`, `gelt-ai-stage1`, `gelt-brk-fixture`, `gelt-crypto-observer-operator`, `gelt-crypto-shadow`, `gelt-paper-phone`, `gelt-paper-rollback-fixture`, `gelt-verify-build`, `options-fixture-generator`, `orchestrator`).
- Follow-up Stage 2b-2..2b-6 PRs remove `v2/` and 310 stale pre-FLEET specs in `<250`-file chunks (consuming remaining SHA-pinned `.github/diff-approvals`).
