---
ticket: FLEET-584
scope: agent POST reliability
activation: false
---

# Rule 17 agent turns

`pkg/agent/antigravity.go` separates five conversational turns from attempts
within one turn. Each turn marshals once and generates a fresh 128-bit key
before its attempt loop. Only a successful response reaches the existing
tool handler. Redirects and request body replay by the transport are disabled.

The existing constructor sends once. No upstream deduplication guarantee
was verified. Only use `NewIdempotentAntigravityAgentClient` with a receiver
known to deduplicate the key and downstream effects across the retry window.
This opt-in permits at most three attempts on 429 or 503 under one 30-second
turn deadline or an earlier caller deadline. Transport and body failures
stop immediately. Cancellable jittered exponential waits respect delay seconds
and HTTP dates. Conflicting or excessive advice stops retries. A separate
Dispatch call starts a new operation, so never blindly resubmit after failure.

## Offline evidence

`go test -v ./test/archcheck/...` on base `a74835a` reported
`17 findings=1` at antigravity.go:57. Afterward it reported `17 findings=0`.
Both runs showed 18 existing islands and `new=[]`. No checker edits.

`go test -p 2 -count=1 ./pkg/agent/...` passed. In
`pkg/agent/antigravity_test.go`, loopback servers and synthetic transports
exercise per-turn identity, identical retry bytes, attempt limits, both
Retry-After forms, cancellation, redirects and ambiguous failures. The
multi-turn fixture uses an unknown tool name. No external receiver was used.

For retry-enabled 429/503 failures, the client reads at most 512 bytes
before closing the response. Structured warnings include class, status,
attempt, action and a fixed excerpt label. No upstream text is emitted.
The synthetic 429/503/429 sequence verified two retry records, exhaustion,
bounded reads, one close per body and redaction of request and response data.
