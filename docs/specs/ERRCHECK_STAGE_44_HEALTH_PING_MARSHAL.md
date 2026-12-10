---
type: Specification
title: Errcheck burn-down stage 44 health ping request encoding
timestamp: 2026-12-10T00:00:00Z
status: implemented
execution_enabled: false
---

# Errcheck burn-down stage 44 health ping request encoding

## Behavior

`checkMCPReachable` now returns a failed diagnostic with context if it cannot
encode the JSON-RPC ping request. It does not issue an HTTP request with an
empty body after a serialization error.

## Decision and scope

The request currently contains only a fixed JSON-RPC version, integer ID, and
method string, so the error path is defensive and does not change normal ping
behavior. The focused success test uses an in-process `httptest` server. No
external provider, broker, order, or strategy runner is contacted.

## Verification

- `go test -p 1 ./pkg/health -run '^TestRunPreMarketCheck_Success$' -count=1` — passed (exit 0; `ok gelt/pkg/health 0.004s`).
- `git diff --check` — passed (exit 0).
- Initial fresh functional and adversarial reviews of the complete two-file
  packet over base `9db4662a49884f3def35a57b892c15ff1431c81c` — both reported
  no blocker or high findings.
- Final functional/adversarial review, exact-head hosted CI, and post-merge
  master CI receipts are tracked on the delivery PR.
- No local full lint, race, fuzz, build, or vulnerability scan is run under the
  current verification constraint.

## Changed files

- `pkg/health/diagnostic.go`
- `docs/specs/ERRCHECK_STAGE_44_HEALTH_PING_MARSHAL.md`
