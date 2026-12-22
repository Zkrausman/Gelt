---
ticket: FLEET-543
base: a74835a316161e91f9796ddd4bc792f320184718
scope: documentation only
activation: false
---

# Architecture map evidence

`docs/ARCHITECTURE_MAP.md` maps the Linux command roots, four functional
pillars, test and operations directories, and maintenance boundaries.
This spec records the baseline and the reasoning behind the labels.
No code, workflows, services, credentials or ownership rules changed.

## Reproduce from the clean baseline

Use the repository root with local Go 1.26.12, cached dependencies and
a local origin/master. The command graph excludes test imports. Compare
the inventory to the full command closure, including both build tags.

```sh
export GOFLAGS=-buildvcs=false GOTMPDIR=$HOME/.cache/gotmp GOMAXPROCS=2
export LC_ALL=C GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local
tags=gelt_btc_paper,gelt_openai_costs
go list -p 2 ./cmd/...
go list -p 2 -tags="$tags" -f '{{.ImportPath}} {{.Name}} {{.GoFiles}}' ./cmd/...
comm -23 <(go list -p 2 -tags="$tags" ./internal/... ./pkg/... | LC_ALL=C sort) \
         <(go list -p 2 -tags="$tags" -deps ./cmd/... | LC_ALL=C sort)
go list -p 2 -tags="$tags" -f '{{.ImportPath}} {{.Imports}} {{.TestImports}} {{.XTestImports}}' ./...
go test -p 2 -count=1 -v -run '^TestArchitecture$' ./test/archcheck/...
wc -l docs/ARCHITECTURE_MAP.md
```

The map measured 109 lines. Git object checks resolved 79 distinct source
paths against origin/master, including both links and package-relative
source files. Both classification tables matched the same sorted inventory.

Six default and eight tagged main packages matched the command table.
The two extra commands are BTC Paper and OpenAI Costs. The attended
command's headless Linux file contains the BRK150 flag. The older CLI
examples in README.md predate this inventory.

Archcheck passed with 29/47 reached (61.7%), 18 unreached and zero new.
The sorted go list difference matched all 18 paths. No imported module
outside internal and pkg enters this denominator. The owner-authorized
future FLEET-582 work is excluded until it lands.

## Observed unreached packages

The importer column lists direct non-test Go importers inside this
repository. A dash means no such importer. Package-local tests can still
exercise a package without an import. Classification is a proposal based
on source responsibilities, never a reachability exception or removal order.

| Import path | Direct importer | Classification | Source evidence |
| --- | --- | --- | --- |
| gelt/internal/accounting | — | WIRE_INTO_SPINE | ledger.go Replay and FLEET-558 book reconciliation |
| gelt/internal/aismoke | — | LEGACY_CANDIDATE | runner.go exchange reservation flow |
| gelt/internal/aistage1 | — | LEGACY_CANDIDATE | evidence.go and one-shot preparation variants |
| gelt/internal/bench | — | LEGACY_CANDIDATE | components_test.go and replay_test.go benchmarks |
| gelt/internal/metrics | — | WIRE_INTO_SPINE | exporter.go and ops/monitoring/README.md snapshot contract |
| gelt/internal/observer | — | LEGACY_CANDIDATE | control.go process-local fence |
| gelt/internal/proptest | — | LEGACY_CANDIDATE | money_test.go and compile_test.go fuzz functions |
| gelt/pkg/agent | gelt/pkg/orchestrator | LEGACY_CANDIDATE | antigravity.go client |
| gelt/pkg/ai | — | LEGACY_CANDIDATE | crypto_runner.go and budget_store.go |
| gelt/pkg/options/replay | — | LEGACY_CANDIDATE | replay_test.go synthetic pricing regression |
| gelt/pkg/orchestrator | — | LEGACY_CANDIDATE | dispatcher.go client dependency |
| gelt/pkg/portfolio | — | WIRE_INTO_SPINE | drift_planner.go PlanDrift and FLEET-559 dry-run limits |
| gelt/pkg/reportdir | — | LEGACY_CANDIDATE | reportdir_linux.go LoadDirectory |
| gelt/pkg/sentiment | — | LEGACY_CANDIDATE | provider.go RedditProvider and scorer.go |
| gelt/pkg/server/auth | — | WIRE_INTO_SPINE | auth.go Guard and FLEET-534 disabled operator boundary |
| gelt/pkg/strategies/offlinefixture | — | LEGACY_CANDIDATE | spot_bars.go CheckSpotBars imported by internal/proptest tests |
| gelt/pkg/telemetry | — | LEGACY_CANDIDATE | thneed_backend.go thesis dependency |
| gelt/pkg/thesis | gelt/pkg/portfolio, gelt/pkg/telemetry | LEGACY_CANDIDATE | thesis.go journal and synchronization |

The four integration candidates have a specific offline reconciliation,
snapshot, planning or operator interface. Connecting even one package
can transitively change the count. For example, importing portfolio also
reaches thesis. Recompute the graph before implementing a follow-up.
