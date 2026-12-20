---
name: ticket-delivery
description: One-pass delivery for every Gelt ticket, including local changes, Jules work and persisted research.
---

# Ticket delivery

1. Assign one writer. Implement only approved scope. Draft the completion
   spec in docs/specs/ with YAML frontmatter, files, invariants and evidence.
2. Run focused deterministic checks and the Linux gates in AGENTS.md including
   `go test -race ./...`, `go vet ./...`, `git diff --check` and `git status --short`.
   Inspect the complete diff, exits and untracked artifacts. Resolve failures.
3. Freeze the candidate. Follow [review packet](references/review-packet.md)
   for exactly one fresh read-only review, maximum one round. Use
   `gpt-6-luna` (max) for routine work or `gpt-6.2-sol` (high) for any
   money, order, Stop or promotion path. Never stack reviewers.
4. PASS permits verification. For REAL BUG: <concrete repro>, reproduce it,
   fix only that issue with the same writer and run focused regression checks.
   Record the reviewed SHA and correction delta separately. No second review.
   STATUS: BLOCKED is a valid outcome. Halt on missing proof, unresolved
   findings, safety conflicts, scope drift or failed verification.
5. Verify the final source and record base, head, tree, review outcome,
   checks and mergeability in the PR. Require exact-source hosted CI.
   If a repo rule changed your implementation, include `Applied [rule-id]: file:symbol` in the PR body (omit if none).
   Recheck these identities and mergeability immediately before authorized
   merge. On drift, stop and report the changed evidence. Never carry a
   verdict to unrelated changes or automatically restart review.
6. Require heavy pre-launch testing before any live launch, including
   failure, restart, Stop, expiry and reconciliation paths. Tests grant
   no activation, spending or Tier 3 authority.

Jules follows this same policy. The parent monitors, verifies and records
results. Self-review cannot substitute for the independent pass. Keep
Linux-only delivery and all repository protections in AGENTS.md.
