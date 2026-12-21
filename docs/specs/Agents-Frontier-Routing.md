---
type: Specification
title: Frontier model routing and read-only verifier permissions for .codex/agents
status: offline
activation: false
---

## Scope and changed files

- `.codex/agents/verifier.toml` raises `gpt-6.2-sol` from `high` to `xhigh` and replaces the blanket tool ban with bounded read-only file/grep inspection of 1-hop callers, callees, and shared types while preserving Blind-Ownership, Zero-Flattery, `STATUS: BLOCKED`, and zero edits/state-changing commands.
- `.codex/agents/investigator.toml` lowers `gpt-6-luna` from `max` to `high` for fast read-only repository Q&A and symbol lookups.
- `.codex/agents/reviewer.toml` adds a dedicated `gpt-6-luna` (`max`) role for mandatory 1-pass fresh-context routine PR diff and 1-hop caller review (`PASS` or `REAL BUG: <concrete repro with file:line>`).
- `.codex/agents/spine.toml` adds a `gpt-6.3-astra` (`high`, escalating to `xhigh` on complex cross-engine seams or formal specs) Wave-Closer Spine integration writer role.
- `docs/specs/Agents-Frontier-Routing.md` records the scope, boundaries, and verification evidence.

`.codex/agents/implementor.toml` (`gpt-6.3-astra`, `medium`), `~/.codex/config.toml`, production Go/Python packages, `go.mod`, and live services are untouched.

## Safety boundaries

- `verifier.toml` and `reviewer.toml` remain strictly read-only (no edits, builds, state-changing tests, network calls, or git writes; max 1 pass).
- `spine.toml` enforces single-owner file scope and forbids self-approval, service activation, guard bypasses, or merging.
- This change does not activate trading, alter risk limits, or modify provider spending caps.

## Focused evidence

- All 5 `.codex/agents/*.toml` files parsed cleanly with Python `tomllib` (`implementor=gpt-6.3-astra/medium`, `investigator=gpt-6-luna/high`, `reviewer=gpt-6-luna/max`, `spine=gpt-6.3-astra/high`, `verifier=gpt-6.2-sol/xhigh`).
- Hosted CI (`diff-guard`, `build-and-test`, `research-python`) runs against the pushed head commit before merge.
