---
title: Gelt repository agent workflow and diff guard
ticket: FLEET-504
scope: Gelt only
---

# Contract and completion report

AGENTS.md retains Paper authority, the real-money lock, spend, Stop, expiry,
owner inventory, vendor diagnostics and Linux verification rules. No trading,
service, permission or cross-repository changes belong in this slice.

The ticket-delivery skill and review packet, both Jules skills and READMEs,
and the orchestration implementation packet and report template share a
single blind review. Use Luna max for routine tickets and Sol high for
money, orders, Stop or promotion. Reproduce and test a concrete correction
once. Missing evidence blocks acceptance. Record review and CI in the PR.

The [native agent format](https://developers.openai.com/codex/subagents/)
in .codex/agents/{investigator,implementor,verifier}.toml expresses read-only
work and single-writer ownership through instructions. Agents inherit parent
permissions. These files do not establish a separate sandbox.

## Pull request guard

.github/workflows/ci.yml runs scripts/test_diff_guard.py and then
`python3 scripts/diff_guard.py BASE HEAD` with the PR merge base and head.
Use committed trees. The guard scans added lines for the live host and Go
Skip selectors, compares module paths parsed by Go, and treats test renames
as deletions. Existing backlog and module version changes stay out of scope.
This textual check cannot establish runtime endpoint safety.

Only AGENTS.md, docs/**/*.md and Go test lines explicitly marked
`Tier 3 (locked)` may document the live host. No production exception.
For an owner-approved test deletion, skip or new requirement, record the
exact emitted JSON array in .github/diff-approvals in a separately reviewed
base change with owner evidence in its PR. Each line binds the rule, path,
old and new Git object IDs and dependency if applicable. Same-PR markers
have no effect. Remove spent markers to prevent reuse.

## Evidence

Temporary Git fixture tests cover a typo, ordinary test, Paper URL, locked
examples, production URL, unmarked test URL, deletion, skip variants,
dependency addition, version change and scoped approval matching.
All three TOMLs parse with the documented keys. Local Codex prompt rendering
loads the lean guide without the retired environment command. It does not
demonstrate native role dispatch. See the PR for exact command receipts.
