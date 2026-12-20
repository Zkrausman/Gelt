# Jules Research Handoff Skill Package (`jules-research-handoff`)

Standardizes read-only Jules research sessions and ensures their validated findings are persisted through a ticketed documentation PR before the human archives the session.

## Lifecycle

```mermaid
graph LR
    A[Dispatch read-only Jules research] --> B[Structured report]
    B --> C[Parent validates against master]
    C --> D[Save docs/specs report]
    D --> E[Draft completion specification]
    E --> F[One blind review]
    F -->|REAL BUG| G[Fix and test] --> H
    F -->|BLOCKED| S[Stop]
    F -->|PASS| H[Verify, commit, push and open ticketed PR]
    H --> I[Confirm PR URL and mergeability]
    I --> J[Confirm merged commit on master]
    J --> K[Tell human to archive Jules conversation]
```

Follow ticket-delivery once per ticket. Send only the spec and diff to one fresh read-only reviewer, gpt-6-luna (max) for routine work or gpt-6.2-sol (high) for money, order, Stop or promotion. On PASS verify the final source. On REAL BUG: <concrete repro> fix on the same branch and rerun focused and required checks. Accept STATUS: BLOCKED as a stop. Never repeat review. The parent owns persistence and reporting. Retain the conversation until merge.
