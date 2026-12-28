---
ticket: FLEET-787
issue: 584
title: Twelve planted mutations for offline trading and Train+Val gates
validation_base: 8e27258b369497aee4cbb309b755ba190489ca5e
tier: 1
status: NOT_QUALIFIED
route: ROUTE_SHADOW_ONLY
tier3_locked: true
evidence: synthetic
---

## Scope

The two added files are `test/proptest/holdout_airlock_mutation_test.go`
and `docs/specs/FLEET-787.md`. Existing tests and production code stay
unchanged. Each named subtest exercises a control and then challenges a
production boundary. All timestamps, prices, positions and identities are
invented. No strategy receives qualification or execution authority.

The path-based APIs require a private directory. The suite verifies that
`/dev/shm` is Linux tmpfs before creating any state there. It fails if
that memory-backed filesystem is unavailable. It removes its own directories
after each case. It never consults a lake, external tape path, broker or
credential. There are no sleeps or wall-clock trading inputs.

## Mutation matrix

| # | Production entry point | Control and mutation | Required observation |
|---|---|---|---|
| 01 | `barbell500.EvaluateManifest` | Move the ETF session from 2025-09-10 23:59:59 UTC to 2025-09-11 00:00:00 UTC | Only the control reaches the deliberately mismatched crypto pin. The mutant stops at the ETF Train+Val cutoff with no result. |
| 02 | `backtest.ReadDossier` | Flip one bit in the last byte of the independently supplied manifest SHA-256 | The correct pin populates `manifest_sha256` and reaches missing packet evidence. The changed pin fails at the manifest with no folds. |
| 03 | `options.WatchSymbols` | Clear `tier3_locked` on a replayed open spread | The control returns both contracts. The unlocked receipt returns an error and no symbols. |
| 04 | `options.WatchSymbols` | Change only `ROUTE_SHADOW_ONLY` to `ROUTE_PAPER` | No watch symbols escape the rejected receipt. |
| 05 | `router.VerifyMultiSleeveIsolation` | Mark 0.005 BTC at $75,002 then $75,000 with $50 cash | $425.01 stays active. $425.00 halts and flattens both sleeves once. The halt survives a rebound. |
| 06 | `router.Simulate` | Reduce total BTC by 0.000000001 before flattening 0.0025 BTC | The control leaves 0.000207247 BTC. The mutated claim fails inventory admission before dispatch, with no partial plan. |
| 07 | `barbell500.SimulateForward`, `ForwardEquities`, `risk.Governor.PreTrade` | Raise the crypto cap from $150 to $150.01 after an actual InvVol resize to $300 and $150 | The shadow governor scales the oversized proposal back to preserve $50. Replay rejects the $450.01 cap total and emits no marks. |
| 08 | `money.WireDecimal.UnmarshalJSON` | Replace the decimal string 166.67 with the rational string 500/3 | Decode fails and preserves the previous value. |
| 09 | `backtest.DiagnoseCausalBars` | Move the middle hourly bar one hour beyond the final bar | Admission identifies the final timestamp as the first reversal. |
| 10 | `options.ForwardSnapshots` | Cross the bid above the ask or zero either quote side, recomputing the synthetic snapshot digest | The control opens a spread. No invalid quote returns marks. |
| 11 | `lifecycle.Run`, `Preview` | Retry a committed bar, then append a complete duplicate-key receipt with the next sequence number | Retry appends nothing. Recovery rejects the duplicate identity and leaves the snapshot and journal unchanged. |
| 12 | `lifecycle.Run`, `Preview` | Raise realized slippage from 15 to 15.01 bps against 5 bps modeled | Drift of 10 bps retains the allocation. Drift of 10.01 bps demotes on that bar with reason `SLIPPAGE_DRIFT` and zero allocation. |

The first two controls isolate admission. Second-resolution timestamps
cannot pass the later daily replay calendar, and the dossier intentionally
has no supporting artifacts. Case 02 exercises the qualification dossier's
manifest pin. It does not invoke the private command that selects a frozen
barbell candidate. Case 07 also feeds the caps to a separate shadow
governor with the ETF budget earmarked and only ETH in its universe.

## Verification

The untouched starting commit `6c703d0b192dee0f2c258f6517d80a5a1d8f5c01`
passed the full property package in **46.355s** with the race detector.
The existing `TestBarbellMetamorphic` alone took 15.03s.
The owner-approved timing clarification in #584 applies the two-second
limit to the twelve new cases. The entire package is still run without
filtering, skipping or changing its previous tests.

Use Go 1.26.12 with `GOFLAGS=-buildvcs=false`, `GOMAXPROCS=2` and
`GOTMPDIR=$HOME/.cache/gotmp`. Timings are the uncached Go package results
under the shared heavy-test lock, excluding build and queue time.

```sh
go test -race -p 2 -count=1 -run '^TestHoldoutAirlockMutations$' ./test/proptest/...
go test -race -p 2 -count=1 ./test/proptest/...
```

On the validation base above, **12/12 passed** in 0.19s, with **1.213s**
reported by Go for the focused command. The full property package passed
in **47.031s** with the new cases included. The earlier 46.355s baseline
and these runs are individual measurements on a shared host.

The full repository passed both ordinary and race tests (57 packages with
tests). Vet, build, golangci-lint v2.15.0 against the validation base,
govulncheck v1.10.0 in default text mode and all 31 diff-guard unit tests
passed. No production files, test budgets or dependency pins changed.
