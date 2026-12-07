---
type: AI Instructions
title: Gelt V2 Agentic Rules and Guardrails
description: Scoped rules for V2 (Node 22/TypeScript, Next.js/React v2/web, v2/server, v2/worker) and ZAR-213/ZAR-215 baseline constraints.
---

# Gelt V2 Scoped Instructions

These rules apply specifically to work inside `v2/` (Node 22/TypeScript). Root [AGENTS.md](../AGENTS.md) continues to govern all V1 Go code and repository-wide delivery gates.

## ZAR-213 additive V2 supplement (2026-09-18)

The root rules continue to govern all V1 Go code; Go 1.26.1 build/race/vet CI
is preserved. V2 alone uses Node 22/TypeScript, Next.js/React `v2/web`, upstream
market/analysis `v2/server` and separate non-executing `v2/worker`. This approved
supplement does not migrate or erase V1 language/telemetry/concurrency policy.
Run these additive checks from the checkout root. Install via the retained
`v2/package-lock.json`; run V2 unit tests/build/offline smoke alongside Go checks.
See `docs/specs/ZAR-213-V2-Baseline.md` and `v2/README.md` for the precise commands.

Market/analysis data is not broker execution truth. Future worker alone owns the
execution ledger; UI/BFF is not execution authority. No generic MCP proxy or V1
order fallback. Exact decimals, explicit user confirmation, fee-inclusive ≤$10,
fail-closed unknown outcomes/manual reconciliation and protected-route
session/Origin/Host/CSRF controls are downstream requirements, not M2 features.
Keep M2 local-only and disabled; do not introduce provider/broker credentials,
order routes, deployment activation or fabricated telemetry. Never treat optional
upstream AI/portfolio API-key controls as execution security.

## ZAR-215 durable execution ledger constraints

M4 uses one lifecycle-owned worker `better-sqlite3` connection, explicit separate
private provisioning, WAL/FULL and a persistent non-stealable writer marker. No
public ledger write route, dispatcher, provider invocation or order state machine.
Monetary values are bounded exact decimal strings, never JS/SQLite floating point.
Requested order values must never stand in for actual observed executions/fees.
Every read and append must use transaction-local canonical/relational replay of
stored facts and compare the persisted projection; neither cached projections nor
schema-only timeline decoding are safe. Corruption/uncertain persistence poisons
the handle and retains ownership. See `v2/LEDGER-API.md` and
`v2/LEDGER-OPERATIONS.md`; preserve all M3 security and native Windows tests.
