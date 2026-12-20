# Jules Orchestration Report Template

Use this exact structure for every user-facing orchestration update. Immediately before writing it, query Jules for all tracked sessions and GitHub for all associated PRs; do not reuse stale results.

## Your actions

| Priority | Action | When |
| --- | --- | --- |
| — | None. | — |

## Status updates

| Ticket / session | State | Parent action completed | PR / archive state |
| --- | --- | --- | --- |
| — | — | — | — |

Rules:
- Keep human actions out of the status table.
- If a code or research PR is not merged, state `retain conversation` in the archive column.
- If the merged commit is confirmed on `master`, list `Archive session <id>` in **Your actions**; the status table records only `eligibility confirmed`.
- If a completed Jules code session has no PR, list `Publish PR` only in **Your actions**.
- Include every tracked, unarchived Jules session with an open PR or pending remediation, including unchanged sessions.
- If live Jules or GitHub verification fails, state `verification unavailable` and do not infer state or actions from older results.
- A human-confirmed non-API action is a durable receipt, not a pending action. Record it immediately and omit it from future **Your actions** tables.
- Report the one ticket-delivery verdict, any correction, reviewed and final SHAs, base, mergeability and exact-source checks. Halt on drift or missing evidence.
- Name blockers and remediation in status, but do not bury required human decisions there.
