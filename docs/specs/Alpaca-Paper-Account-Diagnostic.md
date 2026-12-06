---
type: Specification
title: M11 explicit Alpaca paper-account diagnostic
timestamp: 2026-12-06T00:00:00Z
status: implementation-candidate
execution_enabled: false
---

# M11 paper-account diagnostic

## Scope and behavior

The explicit `gelt paper-account` command reads the process environment
(`APCA_API_BASE_URL`, `APCA_API_KEY_ID`, `APCA_API_SECRET_KEY` only).
There is no automatic dotenv loading, default endpoint, credential argument,
provider fallback, MCP route, telemetry integration, polling or persistence.
The approved configuration normalizer (#126) rejects non-paper endpoints.
The existing bounded GET-only account reader (#130) performs the sole request.
Only successful validation of its response is reported, not any returned field.
Success exits zero; fixed configuration, response, unavailable, argument or
output failure categories exit one. A short write may leave an output prefix.
Help is static, including all supported help aliases, and lists this network
command separately from supplied-CSV offline commands.

This does not establish execution authority, permissions or trading readiness.
No orders, account mutations, live-broker integration or activation are added.

## Changed files

- `cmd/gelt/paper_account_diagnostic.go`: explicit command and fixed diagnostics.
- `cmd/gelt/main.go`: command dispatch.
- `cmd/gelt/offline_help.go`: static help/discovery outside the offline chooser.
- `cmd/gelt/paper_account_diagnostic_test.go`: mocked read, configuration,
  failure, output and help invariants.
- `cmd/gelt/README.md`: operator-facing documentation.
- This specification.

## Verification and review

Candidate verification and independent review are recorded separately against
the exact commit; this specification is not a claim of acceptance or approval.

Working verification (Go 1.26.1, Linux): focused CLI, broker and configuration
tests passed; build and vet passed on the initial candidate. The explicitly
authorized single read-only check using existing paper configuration exited 0
with the fixed validated-read confirmation; no private output was retained.
The full exact-head verification and review receipts are separate candidate
handoff evidence, not a release or operating-admission decision.
