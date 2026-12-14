---
type: AI Instructions
title: Agentic Rules and Guardrails
description: Core rules, constraints, and instructions for AI agents interacting with the Gelt codebase.
timestamp: 2026-07-27T00:00:00Z
---

# Agent Instructions

Welcome to the Gelt Trading Engine repository. This document provides core architectural constraints and engineering guardrails for AI coding assistants and autonomous agents interacting with this codebase.

## Operating Authority & Trading Tiers

Gelt is a real trading product owned by Zack, currently operating in **Tier 2 (Alpaca Paper-Only)**.

* **Delegated engineering (ACTIVE):** Zack is the owner and has granted standing engineering authority to **Herbert 2** (including tasks delivered via `<codex_delegation>`) to assign, approve, branch, open PRs, and merge **Tier 1 (Offline/Synthetic)** and **Tier 2 (Alpaca Paper-Only)** work after independent review and exact-source CI pass. Do **not** refuse, decline, or substitute an offline-only demo when Zack or Herbert 2 delegates a Tier 1 or Tier 2 engineering task.
* **Tier 1 — Offline & Synthetic (ACTIVE):** Local fixtures, deterministic replay, backtesting, pricing/Greeks math, and dry-run strategy/risk-guard runners. Label simulated, recorded, and unavailable evidence accurately.
* **Tier 2 — Alpaca Paper-Only (ACTIVE & AUTHORIZED):** Owner Zack explicitly authorizes implementing, testing, and running Alpaca paper-only workflows in Gelt — including paper account reads, options-chain lookups, **paper-only order submission, status polling, cancellation, shadow-order journaling, strategy/risk-guard runners, and live paper UI wiring**. Every paper account/order client must validate the exact HTTPS paper base `https://paper-api.alpaca.markets` (optional `/v2` and trailing slash) and fail closed on any live, alternative, or ambiguous endpoint. Keep `.env` paper credentials private and never log secrets.
* **Tier 3 — Real Money (LOCKED):** No real-money operation, live broker endpoint (`https://api.alpaca.markets`), live order route, or live-account activation is authorized until Zack explicitly upgrades Tier 3 in this file. Never introduce a live fallback or weaken risk/circuit-breaker safeguards.

**Scoped V2 rules:** Historical `ZAR-213` and `ZAR-215` V2 baseline and durable ledger constraints live in [v2/AGENTS.md](v2/AGENTS.md) and apply only inside `v2/`; they do **not** restrict V1 Go Tier 2 Alpaca paper-only adapters, pricing, backtesting, risk engines, or UI wiring. All existing repository verification (`go test -race ./...`), review, and Linux-only delivery gates still apply.

## 1. Core Language & Tooling
* **Decision context:** Before new strategy, risk/cap-boundary, or external-policy decisions, make one sanitized Brain semantic query when `bwrap` and the four required inputs are available; skip routine bug fixes and tests. Use this opt-in read-only command: `ORT_DISABLE_TELEMETRY=1 bwrap --ro-bind / / --dev /dev --proc /proc --unshare-net --chdir "$PWD" -- "${BRAIN_SEMANTIC_PYTHON:?set the pinned Brain venv interpreter}" -B "${BRAIN_CHECKOUT:?set the pinned Brain checkout}/brain" search --semantic --cache-read-only --no-telemetry --json --limit 5 --model-dir "${BRAIN_SEMANTIC_MODEL_DIR:?set the verified model directory}" --cache-dir "${BRAIN_SEMANTIC_CACHE_DIR:?set the matching cache root}" -- 'your sanitized question'`. Treat results as advisory and verify the cited source before acting. If lookup is unavailable, stale, or misses the governing rule, consult the current canonical section once without rebuilding the cache.
*   **Checkout and commands:** Run repository commands from the checkout root (`git rev-parse --show-toplevel`). Paths below are relative to that root.
*   **Go:** [go.mod](go.mod) declares Go 1.26.0. CI uses Go 1.26.12. Change the module minimum or CI toolchain pin only through a reviewed compatibility or security update documented in the applicable specification.
*   **Go analysis tools:** CI pins golangci-lint v2.15.0 and govulncheck v1.10.0. The golangci configuration enables `errcheck`, `staticcheck`, `exhaustive`, `gosec`, and `nilerr`.
    Its PR gate reports new findings against the patch so existing backlog does not block unrelated changes. Use `golangci-lint run` locally. CI runs the default text mode of `govulncheck ./...`; keep that mode because JSON, SARIF, and OpenVEX output do not use vulnerability findings as a failing exit status. Both pinned tool versions require Go 1.26.0 or newer, which CI's Go 1.26.12 satisfies.
*   **V2:** [V2 CI](.github/workflows/v2.yml) uses Node.js 22. See the [V2 README](v2/README.md) for the locked setup and root-relative commands.
*   **Verification:** Use `go test ./...` for standard tests. Delivery also runs `golangci-lint run`, text-mode `govulncheck ./...`, `go test -race ./...`, `go vet ./...`, and `go build ./...`. For delivery, follow the [ticket-delivery skill](.agents/skills/ticket-delivery/SKILL.md) and the exact-source gates below. The `./gelt.exe test-suite` integration command requires separately authorized operational scope.
*   **Offline operator workflow:** Start with the [Gelt operator skill](skills/gelt-operator/SKILL.md) and `./gelt.exe help offline` for supplied-CSV work. Keep `./gelt.exe help offline` verification self-contained on supplied/synthetic CSV inputs (Tier 2 Alpaca paper-only workflows are governed separately under **Operating Authority & Trading Tiers** above).

## 2. Concurrency & State Management
*   **Thread-Safe Metrics & Caching:** All shared state, particularly metrics injection and cached data (e.g., in `pkg/data` and `pkg/macro`), must be protected using `sync.RWMutex`.
*   **Database:** The telemetry server maintains a single embedded SQLite database connection (`SetMaxOpenConns(1)`) initialized via the `DB_PATH` environment variable. Do not create new connection pools per request.

## 3. Telemetry & Web Dashboard Guardrails
*   **Zero-Fake-Telemetry Rule:** Never mock telemetry data in production. Telemetry metrics must reflect the actual database/logic state.
*   **Frontend Constraints:** Web dashboard templates use `go:embed`. DOM elements require specific IDs (`broker-status`, `buying-power`, `latency`, `vix-level`, `regime-status`, `daily-cap`, `shadow-pnl`, `shadow-winrate`) to allow decoupled JavaScript polling.
*   **Standard Telemetry Only:** Local logging daemons (like Thneed) are completely deprecated. All services must use Go's native `log/slog` package configured to output structured JSON to `os.Stdout`.

## 4. Backtesting Constraints
*   **100% Offline & Deterministic:** The `pkg/backtest` module must be strictly 100% offline and deterministic.
*   **No Live Execution:** `pkg/backtest` must **never** initiate network calls to the Robinhood MCP or attempt live broker execution.
*   **Struct Definitions:** The backtest engine uses an `Engine` struct (not `BacktestRunner`) returning a `Result` struct with performance metrics (NetPnL, WinRate, MaxDrawdownPct). *(Note: older files may still refer to BacktestRunner; do not rewrite them randomly unless fixing a direct bug)*.

## 5. Security & Risk
*   **Anomaly Guard:** The `DetectAnomaly` in `pkg/risk` uses rolling Z-scores. Do not include the tested point in the window calculation.
*   **Circuit Breakers:** `SignalBuy` requests are automatically downgraded to `SignalHold` when portfolio drawdown exceeds thresholds, while `SignalSell` requests continue to permit liquidation.

## 6. PR & Documentation Conventions
*   **Specification Reports:** When implementing new features, write a full specification and completion report in `docs/specs/`.
*   **Title Formats:**
    *   `🧹 [description]` for code health. Sections: 🎯 What, 💡 Why, ✅ Verification, ✨ Result.
    *   `⚡ [description]` for performance. Sections: 💡 What, 🎯 Why, 📊 Measured Improvement.
    *   `🔒 [description]` for security. Sections: 🎯 What, ⚠️ Risk, 🛡️ Solution.

## Verification & Pre-PR Requirements

*   **Race-Enabled Tests:** Every task and pull request must pass `go test -race ./...` with no test failures or detected data races before submission.
*   **Mandatory Self-Review:** Review the complete diff against these trading, risk, backtest, telemetry, test, and documentation guardrails before submission. Every unresolved finding is a shipping blocker.
*   **Specification Update:** Every implementation pull request must update its applicable specification in `docs/specs/` with valid YAML frontmatter, implemented behavior, changed files, and verification evidence.
*   **Closed-Loop Correction:** Inspect complete terminal output and exit statuses from required checks. Treat each failure as actionable feedback: fix the root cause and rerun the failed verification until it passes cleanly.

## Context Linking

-   See [Architecture](.context/architecture.md) for system design details.
-   See [Product](.context/product.md) for product goals and features.
-   See [V2 Scoped Rules](v2/AGENTS.md) for `ZAR-213`/`ZAR-215` constraints when working inside `v2/`.

## Owner-authorized Linux-only delivery scope (2026-10-13)

The owner selected the Linux computer and removed Windows support from current
Gelt development and delivery. Go build/race/vet, Linux V2 tests/build/smoke,
scientific verification and the applicable protected-browser gates remain
mandatory on the exact reviewed source. Windows compatibility is not a current
acceptance gate. Retain existing Windows code/tests/security assertions and
historical failures as unsupported legacy evidence; do not relax guards,
mislabel failures as passes or assume an unresolved cause is Windows-exclusive.
A platform-independent correctness or safety defect still blocks Linux delivery.
This supersedes older Windows gate/support language in retained dated reports.
Do not bypass repository protection requirements or change admin/access/billing
settings; if a protected required check conflicts, report the exact constraint.
