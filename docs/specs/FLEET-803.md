---
ticket: FLEET-803
issue: 615
title: Parallel qualification CLI tests
base: 7a70ba19ce52c67560629df0804c0f869e603977
tier: 1
evidence: synthetic
tier3_locked: true
---

## Change and scope

Thirteen top-level CLI tests now opt into the Go test scheduler. The
subprocess dispatcher `TestQualifyMain` stays serial. Four independent
`TestBatch30ManifestCLI` cases also opt in. Every added Go line is a
`t.Parallel()` call. Removing those calls reproduces the seven base
files byte for byte, including the original fixtures, assertions, stress
tiers, failure paths, subprocess settings and time budgets.

Changed files under `cmd/gelt-qualify/` are `capped_core_test.go`,
`edge_test.go`, `main_test.go`, `manifest_test.go`, `plateau_test.go`,
`voltarget_test.go` and `washout_test.go`. The only other change is this
record, `docs/specs/FLEET-803.md`. No workflow, production or timeout changes.

## Isolation audit

| Tests | Ownership and sequencing |
|---|---|
| Capped core, volatility targeting, washout | Each owns a unique 0700 directory from `os.MkdirTemp` with test cleanup. The existing `/tmp/gelt-trainval-…` form is required by `barbell500.defensePaths`. A normal `t.TempDir()` name would fail admission. |
| Dossier and edges | Each owns a separate `t.TempDir()` and runs child commands there. The edge subtests remain sequential because the helper captures the parent directory and rewrites files, including the packet that must initially be absent. |
| Four plateau and signed CLI tests | Each uses its own `t.TempDir()`, fresh tape maps, argument slices, reports and accounting checks. Rewrites occur in order within a test. |
| Manifest parity, refusals and skew | Each has a private `t.TempDir()`. The seven parity subtests share a writable manifest, output path and cross-case uniqueness map. They stay serial within the parallel parent. The direct control still runs alongside its subprocess. |
| Batch 30 | The parent finishes writing both tapes before starting the cases. Children read immutable files and tape inputs. Each direct replay parses fresh panels. Reports, arguments and fee calculations are local to each child. Parent cleanup follows all four children. |

Every CLI call starts the current test executable with
`-test.run=^TestQualifyMain$`. Only that dispatcher changes `os.Args`
inside a marked child. The helpers set `cmd.Env` and, where needed,
`cmd.Dir` on new commands. No parent environment or working directory
changes. Output and diagnostic buffers belong to each invocation. Shared
repository fixtures are read-only. No parallel test writes package globals.
No real market or Holdout data, broker, order or paid service is needed.

## Measurements

On the base, [master CI](https://github.com/Zkrausman/Gelt/actions/runs/52247368846)
timed out in this package at 600.031s, 600.038s and 600.036s on attempts
1–3. Attempt 4 passed in 404.181s on the same source.

Local Linux measurements used Go 1.26.12, `GOMAXPROCS=2`,
`GOFLAGS=-buildvcs=false`, `GOTMPDIR=$HOME/.cache/gotmp` and the shared
`/tmp/zack-gelt-heavy-tests.lock`. GNU time measured each complete command
after acquiring the lock, including build and test startup. CI runs
`go test -v -race ./...` with runner defaults and concurrent packages.
Its package durations and local wall times measure different workloads.

```sh
go test -p 2 -v -race -count=1 ./cmd/gelt-qualify
go test -p 2 -v -count=1 ./cmd/gelt-qualify
go vet -p 2 ./cmd/gelt-qualify
```

| Local run | Wall time | Go package | Top-level passes | Subtest passes |
|---|---:|---:|---:|---:|
| Base race | 600.95s | 600.059s, timeout | 10/14 | 17/17 |
| Base ordinary | 125.04s | 123.880s | 14/14 | 17/17 |
| Parallel race | 276.58s | 274.509s | 14/14 | 17/17 |
| Parallel ordinary | 35.61s | 34.840s | 14/14 | 17/17 |

The local baseline timed out during `TestSignedPlateauCLI`. This is a
censored measurement. The full sequential race duration is unknown.
The parallel race command finished 323.42s below 600s on wall time and
missed the 210s performance target by 66.58s. The unchanged
`TestPlateauCLI` took 241.04s in the baseline test
and 191.30s in the parallel test. Host load varies between measurements.
No retry, timeout override or race-detector adjustment was used.

The completed baseline ordinary run and both parallel runs had identical
sorted sets of 31 passing names with zero skips. Each parallel log recorded
17 pauses and 17 resumptions. The original dispatcher ran once in the
parent and remained the sole selected test in each CLI child. Scoped vet,
build and golangci-lint v2.15.0 against the starting commit passed.

The measurements used the starting commit above. Integration base
`ce8a00de05fd72e1ce19907b59667f78ed9a0be7` added only FLEET-791
operations and documentation changes. Go sources, dependencies and CI
configuration were identical across the two bases.
