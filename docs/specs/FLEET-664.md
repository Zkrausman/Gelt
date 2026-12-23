---
ticket: FLEET-664
base: 6b8b8879a07c14e03d871e8a7278d3b658615260
status: blocked
scope: island reference audit
tier3_locked: true
reserved_btc: "0.000207247"
paid_llm_usd: "0"
activation: false
---

# Reachability audit after FLEET-663

The 90% target remains blocked. The merged baseline has 37 reachable
packages out of 46. Removing five unreachable packages would give 37/41
(90.2%). All eight candidates in scope have active tests that depend on
their implementations. The ninth, server auth, is outside deletion scope.
This spec is the only changed file. No layer entry, waiver, dependency,
fixture, test, service or activation setting changed.

## Inventory

I searched tracked files for package paths, Go imports including tests
and build-tagged files, preparation tags, tool names and exported symbols.
I checked CI, scripts, ops, deployment instructions, package READMEs and
ticket specs. This covers repository consumers. It cannot establish the
absence of external users of exported Go APIs. FLEET-543 labels candidates
for investigation and gives no authority to remove their tests.

| Island | Retention evidence |
| --- | --- |
| `internal/aismoke` | Three local suites exercise reservations, response validation and settlement. `TestReservedUnknownLiabilitySurvivesStoreReopen` depends on the store's recovery behavior. |
| `internal/aistage1` | Cache settlement, recovery and provider tests use the implementation. FLEET-474/475 describe `gelt_stage1_offline_prepare` and `gelt_stage1_persistent_prepare`. The latter selects additional Linux tests including `TestStage1PersistentBuildDisabled`. |
| `internal/observer` | `control_test.go` calls private `newControl` and checks that a late read cannot publish after Stop. Moving that test alone loses its private implementation. |
| `pkg/agent` | Both `pkg/orchestrator/dispatcher.go` and its test import this client. FLEET-584 covers the retry contract. The local tests also verify response close errors. |
| `pkg/ai` | `scripts/gelt-ai-budget-smoke` checks the source and fixture inventory. `deploy/crypto-shadow-operations.md` references approval, campaign and release code. Local budget and restart tests exercise it. |
| `pkg/orchestrator` | `dispatcher_test.go` exercises quota, volatility and concurrency with a mock agent. Legacy build scripts mention a different path, `cmd/orchestrator`. |
| `pkg/sentiment` | `provider_test.go` and `scorer_test.go` cover the Reddit provider and text scoring. Its README describes the public provider and local financial lexicon. |
| `pkg/server/auth` | Its README reserves the operator guard for FLEET-509. FLEET-534 keeps that wiring disabled. Bearer, proxy and rate-limit tests remain in place. |
| `pkg/strategies/offlinefixture` | `test/proptest/bars_test.go` imports `SpotBar`, `SyntheticSpotSource` and `CheckSpotBars`. The external-package spot bar tests also import this path. |

## Removal constraints

The eight in-scope directories contain 28 Go test files. Whole-directory
deletion would trigger the test deletion check in `scripts/diff_guard.py`.
Its intact-move rule requires matching blobs, file modes and platforms.
No migration was authorized. Moving tests alone would leave their package
dependencies unresolved. Renaming dependencies to test files to change
the graph would retain the code and hide production API removal.

## Verification

A temporary Go overlay mapped the absolute paths of all 39 non-test Go
files in the eight candidates to the empty string. Running
`go test -p 2 -run '^$' -overlay <overlay.json>` on those packages plus
`./test/proptest` failed compilation in all nine targets as expected.
Missing declarations included `Store`, `approval`, `newControl`,
`InteractionPayload`, `BudgetStore` and `NewSentimentAnalyzer`. The
dispatcher and property tests also lost their importable dependencies.
No checkout files were removed for this probe.

| TestArchitecture run | Reached | Islands | New islands | Unclassified | New upward edges |
| --- | --- | --- | --- | --- | --- |
| Before audit | 37/46 (80.4%) | 9 | 0 | 0 | 0 |
| After audit | 37/46 (80.4%) | 9 | 0 | 0 | 0 |

Both `go test -p 2 -v ./test/archcheck -run TestArchitecture` runs and
`go test -p 2 -v ./test/archcheck/...` passed. M1, M2, W and 17 each
reported zero findings. L retained one existing finding.

The nine-package `go test -p 2 -json` run passed 203 top-level Test
functions on Linux with default tags. In table order the passing counts
were 15, 33, 2, 10, 127, 3, 4, 3 and 6.

Local `go test -p 2 ./...` did not pass as a whole. With Go 1.26.12,
setting TMPDIR to the same disk directory as GOTMPDIR resolved child
fixture path failures in aistage1, ai and shadow. The remaining failure
was `test/shadow_e2e/research_handoff_test.go:86`. TestResearchHandoff
measured 8.18, 5.45, 5.97 and 5.71 seconds against a five-second limit.
That package had passed in an earlier run with the split temporary roots.
The timing check and all tested source files are unchanged.

A removal plan needs an explicit decision about preserving the tested
implementations and their import paths. This audit leaves the reachability
target open and requests no waiver or operational change.
