---
ticket: FLEET-828
issue: 664
scope: Offline qualification CLI test harness
base: fee3d44e126f2425ee4e87f400f67f9fceed3413
tier3_locked: true
---

# Bound qualification CLI test work

The race suite on the base hit the 600-second package timeout in hosted
run [52462510207](https://github.com/Zkrausman/Gelt/actions/runs/52462510207)
on the first attempt. The rerun passed on the same commit. This ticket
changes only the test harness in
`cmd/gelt-qualify/manifest_test.go` and this record, `docs/specs/FLEET-828.md`.

The first `runManifest` call builds the real CLI once per test process with
the local Go toolchain and module downloads disabled. Only that CLI runs
without race instrumentation. A shared semaphore allows at most
`max(1, runtime.GOMAXPROCS(0))` concurrent invocations with one Go processor
each. The package removes the temporary build directory after all tests.

The helper signature, exit checks, stdout checks and caller assertions stay
intact. A missing manifest value exercises the handler in process. The
existing dossier and edge tests still invoke `main` through `TestQualifyMain`
in the race-instrumented test executable. No production or workflow changes.

## Verification

On Linux with Go 1.26.12, both runs used CPU affinity 0–1, the same local
build cache and `GOMAXPROCS=2 go test -p 2 -count=1 -race ./cmd/gelt-qualify`.
The test result cache was disabled. Wall time includes the Go command and,
for the candidate, the CLI build. Each row is one successful run.

| Source | Go package time | Wall time |
| --- | ---: | ---: |
| Base `fee3d44e` | 344.896 s | 350.47 s |
| Candidate | 84.599 s | 86.13 s |

The local wall time fell by 264.34 seconds (75.42%), exceeding the 65%
target and finishing below 120 seconds. Hosted CI also runs other packages
concurrently, so its timing may differ.

A separate uncached race run passed for `./cmd/gelt-qualify` (94.761 s)
and `./test/archcheck` (5.848 s). Scoped `go vet` and golangci-lint 2.15.0
with `--new-from-rev=fee3d44e` passed for the qualification package.
