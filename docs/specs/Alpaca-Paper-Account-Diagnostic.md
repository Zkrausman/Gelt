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

## Reconciliation and pre-delivery review receipt (2026-12-06)

Original M11 `756f8f73caa1cdf51abc3b7d41cb8786b7e27373` is retained as an
ancestor. Reconciled source `bf95e372454b31b49d42b7b1b8907673530587a0`
merges verified #135 master `c6e9f997abc6186a2b8a17fa1c0515207c9073cb`;
the sole dispatch conflict retained both `paper-account` and `shadow-status`.
The six-file M11 diff against master does not change the #135 implementation
or tests. No V2, scientific, browser or CI workflow source is changed.

On Linux (Go 1.26.1), the focused CLI/broker/config synthetic tests, Go build,
vet, full race suite and `git diff --check` all passed on the reconciled source.
The CLI race suite completed in 57.672 seconds. Fresh independent and adversarial
read-only reviews of that complete diff both explicitly found no blocker or
high-severity findings. No new provider/account request was made in this
reconciliation. The closeout document is included in the subsequent final
review and exact-source verification; the actual final review and hosted CI
receipts are retained separately, not asserted ahead of their completion.
