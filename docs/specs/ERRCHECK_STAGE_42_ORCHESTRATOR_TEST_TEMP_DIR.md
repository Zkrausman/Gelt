---
type: Specification
title: Errcheck burn-down stage 42 orchestrator test temp directory
timestamp: 2026-12-10T00:00:00Z
status: implemented
execution_enabled: false
---

# Errcheck burn-down stage 42 orchestrator test temp directory

## Behavior

The orchestrator bridge test uses `t.TempDir()` for its temporary home and
brain directories. Go removes them at test completion without an unchecked
`os.RemoveAll` call. The journal-file assertion now fails on every `os.Stat`
error, not only a missing-file error.

## Decision and scope

This test-only slice makes fixture cleanup and artifact verification explicit
in `cmd/orchestrator/bridge_test.go`. It has no provider or broker behavior.
The test changes its working directory and points `HOME` and `USERPROFILE` at
the same empty temporary directory, then clears `GEMINI_API_KEY`. This prevents
the bridge's `.env` loader or config lookup from finding user credentials, so
the test takes its neutral no-key fallback before any HTTP request.

## Verification

- `go test -p 1 ./cmd/orchestrator -run '^TestAntigravityAgentBridge_EvaluateThesis$' -count=1` — passed after working-directory isolation (exit 0; `ok gelt/cmd/orchestrator 0.003s`).
- `git diff --check` — passed (exit 0).
- Initial fresh functional and adversarial reviews of the complete two-file
  packet over base `47155e8ae0d14b8479d7efaa25ff1ac9b6dbcab3` — both reported
  no blocker or high findings.
- Final functional/adversarial reviews and hosted CI are release gates; their
  exact-head receipts and post-merge master CI are recorded on the delivery PR.
- No local full lint, race, fuzz, build, or vulnerability scan was run under the
  current verification constraint.

## Changed files

- `cmd/orchestrator/bridge_test.go`
- `docs/specs/ERRCHECK_STAGE_42_ORCHESTRATOR_TEST_TEMP_DIR.md`
