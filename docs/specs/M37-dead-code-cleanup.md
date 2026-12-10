---
ticket: M37
title: Dead code cleanup and stale documentation PR review
status: implemented
date: 2026-12-10
---

# M37: Dead code cleanup and stale documentation PR review

## Objective

Remove only process helpers proven to have no callers, preserve daemon
compatibility and disabled behavior, and give current recommendations for the
open documentation PRs without changing their state.

## Implemented behavior

- Removed `Daemon.spawnOrchestratorBridge`, `Daemon.stopOrchestratorBridge`,
  the private `orchestratorCmd` field, and imports used only by that dormant
  subprocess path. A repository-wide identifier search on the base found no
  callers; `RunBackground` only logs the existing disabled warning.
- Retained `SetAutoSpawnOrchestrator`, its false default, the compatibility
  flag, and the public `DaemonStatus.OrchestratorPID` field. No daemon spawn,
  stop, provider, strategy-runner, or order behavior was added.
- Updated the lifecycle regression to assert the RUNNING status omits the
  `orchestrator_pid` field while auto-spawn is enabled.
- Updated the ZAR-98 status and the prior dead-code audit with the M37 result.
- Reviewed doc PRs #83, #98, and #100–#112 as of 2026-12-10. All were open
  and each exact head had a successful Gelt CI run listed below. GitHub
  reported #83 as mergeable and returned `unknown` mergeability for #98 and
  #100–#112, so this report makes no mergeability claim for those PRs. No PR
  was edited, closed, or merged.

## Stale documentation PR recommendations

These are recommendations based on GitHub state and PR descriptions as of
2026-12-10. The reported CI runs validate repository gates, not editorial or
domain accuracy.

| PR | Current scope and evidence | Recommendation |
| --- | --- | --- |
| [#83](https://github.com/Zkrausman/Gelt/pull/83) | Draft; two legacy backtest CSV documentation changes; last updated Nov 23; Gelt CI #182 passed. | Keep draft until the fallback and CSV parsing descriptions are checked against current `pkg/backtest`; retain the explicit legacy boundary if still accurate. |
| [#98](https://github.com/Zkrausman/Gelt/pull/98) | Draft; standalone roadmap includes a “next 24 hours” plan; last updated Dec 1; Gelt CI #210 passed. | Refresh the expired time-bound plan or relabel it as a dated historical proposal before marking ready. |
| [#100](https://github.com/Zkrausman/Gelt/pull/100) | Draft; one `pkg/data/README.md` provenance-limit sentence; last updated Dec 1; Gelt CI #212 passed. | Keep as a small documentation correction after confirming the wording matches current provider and cache behavior. |
| [#101](https://github.com/Zkrausman/Gelt/pull/101) | Draft; five `pkg/macro/README.md` reporting unknowns; last updated Dec 1; Gelt CI #213 passed. | Verify each item against current macro ingestion and preserve any remaining unknowns as unknowns. |
| [#102](https://github.com/Zkrausman/Gelt/pull/102) | Ready; primary fictional data-reporting reference; last updated Dec 2; Gelt CI #217 passed. | Review the nine examples and evidence checks as the parent document for the related guide series. |
| [#103](https://github.com/Zkrausman/Gelt/pull/103) | Ready; narrow-screen guide adapted from #102; last updated Dec 2; Gelt CI #216 passed. | Merge only after #102 is accepted, or make the dependency self-contained. |
| [#104](https://github.com/Zkrausman/Gelt/pull/104) | Ready; fictional source-correction guide; last updated Dec 2; Gelt CI #218 passed. | Review replacement, withdrawal, conflict, scope, and label-correction distinctions; cross-link from a shared index. |
| [#105](https://github.com/Zkrausman/Gelt/pull/105) | Ready; fictional count-aggregation guide; last updated Dec 2; Gelt CI #219 passed. | Review compatibility of units, overlap, missing components, and distinct-entity examples before landing with the series. |
| [#106](https://github.com/Zkrausman/Gelt/pull/106) | Ready; fictional observation-coverage guide; last updated Dec 2; Gelt CI #220 passed. | Confirm every example distinguishes observed coverage from wider-population completeness. |
| [#107](https://github.com/Zkrausman/Gelt/pull/107) | Ready; fictional timestamp-spacing guide; last updated Dec 2; Gelt CI #221 passed. | Review time-zone, equal-time, irregular-spacing, and absent-observation claims before landing with the series. |
| [#108](https://github.com/Zkrausman/Gelt/pull/108) | Ready; fictional rate-denominator guide; last updated Dec 2; Gelt CI #222 passed. | Verify numerator/denominator compatibility and keep zero-denominator cases explicitly unavailable. |
| [#109](https://github.com/Zkrausman/Gelt/pull/109) | Ready; fictional rounding and precision guide; last updated Dec 2; Gelt CI #223 passed. | Independently check interval and rounding examples; do not imply precision beyond retained inputs. |
| [#110](https://github.com/Zkrausman/Gelt/pull/110) | Ready; fictional format-versus-evidence guide; last updated Dec 2; Gelt CI #224 passed. | Preserve the distinction between a format check and factual support; review the examples as part of the series. |
| [#111](https://github.com/Zkrausman/Gelt/pull/111) | Ready; fictional transformation-lineage guide; last updated Dec 2; Gelt CI #225 passed. | Check that each derivation retains the stated source/version and that examples remain explicitly educational. |
| [#112](https://github.com/Zkrausman/Gelt/pull/112) | Ready; dated educational review evidence register; last updated Dec 2; Gelt CI #226 passed. | Preserve its Dec 1 snapshot boundary, verify cited review receipts, and do not present it as a current review. |

The per-guide recommendations are editorial review work, not findings that the
examples are wrong. All listed PRs remain open; none was changed by M37.

## Changed files

- `pkg/shadow/daemon.go`
- `pkg/shadow/daemon_test.go`
- `docs/specs/ZAR-98.md`
- `docs/specs/Offline-Dead-Code-Audit.md`
- `docs/specs/M37-dead-code-cleanup.md`

## Verification

- `rg -n "spawnOrchestratorBridge|stopOrchestratorBridge|orchestratorCmd" pkg/shadow cmd/gelt` — no source or test matches on the new base.
- `go test -p 1 ./pkg/shadow -run 'TestDaemon_AutoSpawnOrchestrator(DisabledByDefault|Lifecycle)$' -count=1` — passed.
- `git diff --check` — passed.
- Exact-source hosted CI and post-merge master CI are required; local heavy
  race, lint, fuzz, and vulnerability jobs remain deferred.
