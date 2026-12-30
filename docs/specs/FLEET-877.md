---
ticket: FLEET-877
issue: https://github.com/Zkrausman/Gelt/issues/762
base: e8f111d1a75277075652fc3c71a4b065768454dc
scope: Offline gelt-qualify command selection
tier3_locked: true
holdout_accessed: false
---

# Opt-in historical batch commands

## Caller audit

Before editing, searched `ops/` and `test/` for the executable, selectors
and combined-overlay operation. [Release packaging](../../ops/security/build_release.sh)
builds the default binary. The [manifest end-to-end test](../../test/shadow_e2e/manifest_qualify_e2e_test.go)
builds it and uses `-barbell-manifest`, `-etf-tape`, `-crypto-tape` and
`-out`. Architecture checks list it as a command root. No audited caller
requires a sweep. Version checks in `internal/buildinfo` use both spellings.

Both builds retain `-version`, `--version`, positional packet qualification,
`-dossier DIR MANIFEST_SHA256 [markdown]` and the manifest flags above.
`manifest.go` stays untagged and imports `gelt/internal/barbell500`.
The boundary is the CLI. No strategy, replay logic or risk limits changed.

## Opt-in surface

Build from the repository root with `go build -tags legacy_batches ./cmd/gelt-qualify`.
The default binary refuses these commands with exit 2, empty stdout and a
stderr hint to rebuild with `-tags legacy_batches`.

| Selector or operation | Tagged source in `cmd/gelt-qualify/` |
| --- | --- |
| `-batch45-efficiency-veto`, including `-plateau` (Batch 47) | batch45_cmd.go |
| `-batch46-dd-scale` | batch46_cmd.go |
| `-batch48-rank-buffer` | batch48_cmd.go |
| `-batch49-crypto-deadband` | batch49_cmd.go |
| `-batch50-washout` | batch50_cmd.go |
| `-crypto-sizing-screen` | crypto_sizing_screen.go |
| `-veto-crisis-overlay-screen` | veto_crisis_overlay.go |
| `-crypto-compression-screen` | crypto_compression.go |
| `-weekly-cadence-screen` | weekly_cadence.go |
| `-shy-carry-screen` | shy_carry.go |
| `-op replay-combined-overlay` | combined_overlay.go |
| `-crisis-convexity-screen` | crisis_convexity.go |
| `-crypto-washout-screen` | washout.go |
| `-capped-core-ablation` | capped_core.go |
| `-voltarget-stress` | voltarget.go |
| `-plateau-120d`, `-plateau-signedvar`, `-plateau-conjunction` | plateau.go |

`main.go` delegates after version handling. `legacy_dispatch_enabled.go`
retains the original selector order. `legacy_dispatch_disabled.go` also
intercepts reserved malformed forms, including misplaced `-op` and
`-crisis-etf-tape`. The last four table rows historically dispatch only in
first position. Their names can still be positional filenames elsewhere.

## Test coverage

The listed files, `daily_manifest.go` and their matching test files use
the opt-in tag. The manifest-only `TestSignedCLI` moved from
`plateau_test.go` to `manifest_test.go` so both builds still exercise it.
The test helper passes the selected tag to the separately built executable
without inheriting GOFLAGS. `legacy_dispatch_disabled_test.go` exercises
startup, refusals and positional filename handling in the default binary.

A source comparison against the base found all 39 original Test functions
(including TestMain) byte-for-byte intact. No test file was deleted.
Verification uses synthetic fixtures only. No new parameter sweep or
historical evaluation was performed.

## Local evidence

With Go 1.26.12 and parallelism capped at two, the following passed.

- `go test -race -p 2 ./cmd/gelt-qualify/... ./test/archcheck/...` (30.898s and 6.465s)
- `go test -race -p 2 -tags legacy_batches ./cmd/gelt-qualify/...` (93.029s)
- `go test -race -p 2 -exec "env -u GOTMPDIR" -run '^TestManifestQualifyE2E$' ./test/shadow_e2e` (13.250s)
- Scoped vet and golangci-lint new-findings checks for both builds (zero issues)

`go list` reported only `main.go`, `manifest.go` and the disabled dispatcher
as default production sources. The tagged build selected the enabled
dispatcher and all 17 opt-in implementation files.
