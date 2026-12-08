---
type: Specification
title: Errcheck burn-down stage 18 config fixture writes
timestamp: 2026-12-08T00:00:00Z
status: implemented
execution_enabled: false
---

# Errcheck burn-down stage 18 config fixture writes

## Behavior

The legacy empty-config and explicit empty-map fallback tests check their
fixture writes and use owner-only file permissions. The tests continue to
verify the existing default behavior described by ZAR-91; no configuration
defaults, parsing, or runtime behavior changes.

## Decision and scope

Two ignored `os.WriteFile` results in `pkg/config/app_config_test.go` were
reported by pinned golangci-lint v2.15.0 on exact master
`0ccbf3e01c6e61dabb46310c23b75ff0480902f9`. This follows the patch-only
errcheck requirement in `AGENTS.md` (2026-07-27). ZAR-91 documents the
empty-map fallback contract, and the static-analysis report's stage 2
(2026-12-08) established private permissions for malformed config fixtures.
The previous test-only lint stages also fail immediately on fixture setup
errors. No runtime contract is superseded.

## Changed files

- `pkg/config/app_config_test.go`: check both fixture writes and create JSON
  files with mode `0600`.
- `docs/specs/ERRCHECK_STAGE_18_CONFIG_FIXTURE_TESTS.md`: this scope and
  delivery evidence.

## Verification

Focused `go test ./pkg/config` and `go test -race ./pkg/config` passed.
The uncapped `pkg/config` errcheck scan reports no findings, and
`git diff --check` passed. Full repository verification and independent delta
reviews remain pending before delivery.
