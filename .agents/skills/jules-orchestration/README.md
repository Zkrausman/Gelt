# Jules Orchestration Skill Package (`jules-orchestration`)

Coordinates the Gelt parent-agent workflow around Jules sessions and makes human handoffs explicit.

## Lifecycle

```mermaid
graph LR
    A[Dispatch ticket] --> B[Monitor Jules]
    B --> C{Research or code?}
    C -->|Research| D[Validate and persist report] --> E
    C -->|Code| E[One blind review]
    E -->|PASS| V[Verify final source]
    E -->|REAL BUG| G[Fix and test] --> V
    E -->|BLOCKED| S[Stop]
    V -->|Checks pass and merge authorized| F[Confirm merge on master]
    F --> H[Report archive eligibility]
```

All user-facing updates include separate **Your actions** and **Status updates** tables.

Follow ticket-delivery once per ticket. Send only the spec and diff to one fresh read-only reviewer, gpt-6-luna (max) for routine work or gpt-6.2-sol (high) for money, order, Stop or promotion. On PASS verify the final source. On REAL BUG: <concrete repro> fix on the same branch and rerun focused and required checks. Accept STATUS: BLOCKED as a stop. Never repeat review.
