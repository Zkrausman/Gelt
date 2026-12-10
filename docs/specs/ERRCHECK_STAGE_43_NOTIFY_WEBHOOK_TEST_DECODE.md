---
type: Specification
title: Errcheck burn-down stage 43 notification webhook test decoding
timestamp: 2026-12-10T00:00:00Z
status: implemented
execution_enabled: false
---

# Errcheck burn-down stage 43 notification webhook test decoding

## Behavior

The promotion and demotion notification tests now check request-body reads and
JSON decoding in their local HTTP handlers. Handler failures are reported to
the test, return an error response, and still release the wait group so the
test cannot hang on an error path.

## Decision and scope

This test-only slice makes the asynchronous webhook assertions fail on
incomplete or malformed requests. Both tests point `DefaultDispatcher` at an
in-process `httptest` server; no external provider, broker, order, or strategy
runner is contacted. Production notification behavior is unchanged.

## Verification

- `go test -p 1 ./pkg/notify -run '^(TestSendPromotionAlert|TestSendDemotionAlert)$' -count=1` — passed (exit 0; `ok gelt/pkg/notify 0.005s`).
- `git diff --check` — passed (exit 0).
- Initial fresh functional and adversarial reviews of the complete two-file
  packet over base `9f3649c0e4d822e6ee8ae4104458fbdc208cbd18` — both reported
  no blocker or high findings.
- Final functional/adversarial review, exact-head hosted CI, and post-merge
  master CI receipts are tracked on the delivery PR.
- No local full lint, race, fuzz, build, or vulnerability scan is run under the
  current verification constraint.

## Changed files

- `pkg/notify/formatted_hooks_test.go`
- `docs/specs/ERRCHECK_STAGE_43_NOTIFY_WEBHOOK_TEST_DECODE.md`
