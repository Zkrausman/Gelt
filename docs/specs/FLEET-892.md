---
ticket: FLEET-892
issue: https://github.com/Zkrausman/Gelt/issues/795
base: a04e47589e825d27e28a38d6ecae76a02924ec33
scope: Offline barbell500 build selection
tier3_locked: true
holdout_accessed: false
---

# Keep rejected daily screens opt-in

## Caller audit

Before editing, searched all 1,032 Go files under `cmd`, `internal`, `pkg`
and `test` for package imports, symbol uses and same-package dependencies,
including tests and receiver methods. Checked the 69 importing files against
their build constraints and checked batch status in the
[hypothesis ledger](../research/HYPOTHESIS_LEDGER.md). Only the
[opt-in qualification commands](FLEET-877.md) and their tests use the
screen entry points below outside the package.

The default manifest CLI, shadow fleet, Paper bridge, lifecycle, execsim
and shadow end-to-end tests need no legacy tag. The audit also covered
server, observer, ETF shadow, router, property and chaos tests. The
architecture graph's package-name string is not an import.

## Changed files

Each stem below in `internal/barbell500/` denotes both `.go` and
`_test.go`. Both now require `//go:build legacy_batches`.

| Rejected batches | File stems |
| --- | --- |
| 31–33 | `plateau_120d`, `plateau_signedvar`, `plateau_conjunction` |
| 38 | `combined_overlay` |
| 40–44 | `shy_carry`, `weekly_cadence`, `crypto_compression`, `veto_crisis_overlay`, `crypto_sizing_screen` |
| 46–50 | `dd_scale`, `efficiency_plateau`, `rank_buffer`, `crypto_deadband`, `washout_plateau` |

Three untagged files keep shared code available in both modes.

- `manifest_eval.go` takes `pathPolicy.variance` from the 120d grid and
  `signedTrace`, `signedEvent` and `observe` from the signed-variance grid.
  Manifest control and signed forward sizing call the variance method.
  The manifest path still supports its optional trace.
- `overlay_account.go` takes the shared market, allocations, account and
  Calmar calculation from the combined screen, plus `weeklyOpen` from
  weekly cadence. Hysteresis and ER20 still use the full-size lead.
- `overlay_account_test.go` keeps `TestOverlayFrozenParity` and
  `TestOverlayCalmar` in the default suite. The combined allocation
  and shared-breaker scenarios remain in the tagged test file.

All other files stay as they were. This includes `forward*.go`, `episodes.go`,
`replay.go`, `qualification.go`, `qualify_capped_core.go`, `lowvol.go`,
`invvol*.go`, `etf_hysteresis.go` and the manifest variants. A rejected
research result can still have a supported replay or manifest selector.
Batches 34–37 and 45 remain research references, including
`voltarget_2022.go`, `capped_core_ablation.go`, `crypto_washout_rebound.go`,
`crisis_convexity.go` and `efficiency_veto.go`.

## Verification

Go 1.26.12, synthetic fixtures, no historical scoring or account access.
`go list` selects 29 production and 31 test files by default, 43 and 45
with `-tags legacy_batches`. Comparing function text with the base found
all 561 functions unchanged, including all 220 tests. Of these, 147 tests
remain in the default build and 70 more run with the tag. The other three
still require their original separate Train+Val tags. No test file was deleted.

| Local check (`-p 2` for Go) | Result |
| --- | --- |
| `go test -race ./internal/barbell500/... ./cmd/gelt-qualify/... ./cmd/gelt-shadow-fleet/... ./test/archcheck/...` | Passed in 173.613s, 48.860s, 274.000s and 7.127s respectively |
| `go test -race -tags legacy_batches ./internal/barbell500/... ./cmd/gelt-qualify/...` | Passed in 302.569s and cached (CLI also passed uncached in 114.662s) |
| `go test -race -count=1 -v -run '^TestArchitecture$' ./test/archcheck` | 51/52 reachable on both sides. One existing island (`gelt/pkg/server/auth`), zero new islands, zero layer inversions |
| `go build ./...` and `go build -tags legacy_batches ./...` | Both passed |
| `go vet ./...`, golangci-lint v2.15.0 new findings, govulncheck v1.10.0 | Passed. Zero new issues, including tagged lint for barbell500 and gelt-qualify. No vulnerabilities found |
| `go test -exec 'env -u GOTMPDIR' ./...` | Passed, including the compiled manifest end-to-end test |
| Python offline checks | 109 datalake, 37 intake, 24 stats and 32 diff-guard tests passed. Compiled Batch 9 synthetic parity matched all three stress tiers |

For the full suites, compilation used disk `GOTMPDIR`. Test processes used
system temporary storage and umask 0022 for private fixtures. All 60
packages with tests reported race passes across runs. Two invocations of
`go test -race -exec 'env -u GOTMPDIR' ./...` ended with SIGTERM (143).
The first reported all 28 packages under `cmd`, `deploy` and `internal`
passing before termination. The same race flags passed for
`./pkg/... ./research/...` (26 packages) and `./test/...` (six packages,
including `shadow_e2e` in 87.044s). No single full race invocation finished.

The committed diff check is
`python3 scripts/diff_guard.py "$(git merge-base origin/master HEAD)" HEAD`.
The PR records its result against the reviewed commit.
