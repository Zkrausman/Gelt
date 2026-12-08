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

`go test ./...`, `go test -race ./...`, `go build ./...`, and `go vet ./...`
passed on Go 1.26.8. All four repository bounded pricing/risk fuzz targets
passed (3 seconds each). Pinned patch-only lint reported 0 issues using
golangci-lint v2.15.0 source from the local module cache. Go proxy DNS
timeouts prevented `go run ...@v2.15.0`; the cached source at
`golangci-lint/v2@v2.15.0` was built locally with VCS stamping disabled, and
that binary self-reports `(devel)` because the module cache has no Git metadata.
The uncapped `pkg/config` errcheck scan reports no findings. `git diff
--check` passed, and `go.mod`/`go.sum` are unchanged.

Pinned govulncheck v1.10.0 on local Go 1.26.8 exits 3 with 12 reachable
standard-library advisories fixed in Go 1.26.11, plus 2 imported-package and
40 module advisories it reports as not called. The exact-base CI run on
Go 1.26.11 passed: <https://github.com/Zkrausman/Gelt/actions/runs/48164926491>.
Exact-head CI remains a delivery gate.

Fresh independent and adversarial initial reviews reported no blocker/high
findings. Final review of this closeout spec remains pending.
