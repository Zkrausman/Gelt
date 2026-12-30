---
ticket: FLEET-891
issue: https://github.com/Zkrausman/Gelt/issues/794
base: a04e47589e825d27e28a38d6ecae76a02924ec33
scope: Synthetic Stage 2 assembly diagnostics and offline replay isolation
tier3_locked: true
activation: false
holdout_accessed: false
---

# Stage 2 assembly refusals

## Findings

The cause of the intermittent CI refusal is **unknown**.
[Run 52788910419](https://github.com/Zkrausman/Gelt/actions/runs/52788910419)
reported exit 1 with only the generic assembler refusal. Packet 2 took
0.41 seconds and the complete compiled replay reported 445 ms. Those
measurements do not establish expiration of the five-second deadline.

[Run 52798907404](https://github.com/Zkrausman/Gelt/actions/runs/52798907404)
on `97c336d1` narrowed the refusal to `stage=soak_adverse reason=CHECK_FAILED`
at 0.40s, before the first confirmed-cycle audit. Synthetic child results
reproduced that generic label for several different failures, including
an unexpected exit with empty stdout, a wrong status with output and a
report missing required fields. None identifies the historical trigger.

The gate rejects dot-prefixed path components. Private readers also check
ancestor permissions, so even a private leaf beneath a group-writable
non-sticky directory can fail. The output publisher creates the destination
exclusively. An existing directory is invalid. Nested Python producers use
`sys.executable`. The replay supplies an absolute interpreter and a fixed
system search path to the assembler, independent of the caller's PATH.
These are fixture constraints. The CI stderr did not identify which check
failed.

## Changed files

- `ops/paper/soak_drill.py` classifies the child status and streams before
  decoding the KPI report. The healthy child must exit 0 with silent stderr.
  The adverse child must exit 1 with exactly the expected partial-fill
  diagnostic. Both must supply a complete matching report. The standalone
  drill keeps its generic refusal.
- `ops/paper/test_soak_drill.py` supplies synthetic healthy and adverse
  process results. Invalid results must stop before the drag simulation.
- `ops/paper/stage2_assemble.py` keeps the default refusal exactly
  `b"Synthetic Stage 2 assembly refused\n"` with empty stdout and exit 1.
  With `--diagnostic-reason`, a second line identifies the innermost
  assembly operation, for example `stage=soak_adverse reason=CRASH`.
  The stage comes from code, including the two fixed track names. Only
  recognized refusal constants and fixed exception categories are emitted.
  Unrecognized failures in the existing refusal set use `CHECK_FAILED`.
  Child output, exception text, arguments and paths are excluded.
- `ops/paper/test_stage2_assemble.py` checks exact CLI bytes, malformed
  arguments, unsafe ancestry, output reuse, nested failures and a successful
  diagnostic generation. Injected child errors carry synthetic canaries.
- `test/shadow_e2e/tier3_breakeven_e2e_test.go` retains one exclusive
  random 0700 directory directly under `/tmp` and one build. Each sequential
  workflow gets its own 0700 working directory and TMPDIR. The common
  deadline starts before workflow setup. All four workflows, controls and
  the final restored receipt must still finish in under five seconds.
- `test/shadow_e2e/packet2_seal_e2e_test.go` opts into the diagnostic on
  assembly only. The output leaf starts absent. CI prints only a recognized
  stage and reason after matching the entire two-line refusal. Other
  assembler stderr gets a fixed failure message. The verifier and its
  twelve negative controls keep the same contract.

The gate, preflight, network isolation, seal cleanup, exposure checks and
unsigned review policy are unchanged. No live or Paper account is needed.

## Diagnostic categories

| First failed check | Fixed reason |
| --- | --- |
| Wrong exit status and no output | `KPI_EXIT_EMPTY` |
| Wrong exit status with output | `KPI_EXIT` |
| Expected exit status but no output | `KPI_EMPTY` |
| Unexpected stderr | `KPI_STDERR` |
| Invalid encoding, JSON or duplicate keys | `KPI_DECODE` |
| Missing fields or invalid numeric conversion | `KPI_SCHEMA` |
| Evidence fails a value check | `KPI` |

The assembler and Go filter also recognize existing fixed soak and
rehearsal codes such as `PLAN`, `OFF_HOURS`, `DRAG`, `TRIP`,
`PLANNER_FAILED` and `PLAN_MISMATCH`. No free-form text is admitted.

## Verification of the diagnostic extension

`python3 -B -m unittest ops.paper.test_soak_drill.KPIRefusals ops.paper.test_stage2_assemble.Diagnostics`
passed five tests, including exact default and opt-in output for all seven
KPI categories. A source comparison against `97c336d1` found all ten
original KPI conditions unchanged and identical sets of 59 fixed reason
codes in Python and Go.

The scoped Python runs passed all 39 tests. The assembler and gate
suites passed 25 tests in 25.991s, including the empty-environment
success control. The soak suite passed 14 tests in 9.101s.

Both local sequences used the same command under the exclusive builder
lock. The timed interval includes fixture creation, all four workflows,
all twelve refusal controls and restoration. Compilation is separate.

```sh
go test -race -p 2 -count=3 -v -run TestTier3BreakevenReplay ./test/shadow_e2e
```

| Sequence | Compiled replay times | Outcome |
| --- | --- | --- |
| Initial | 5.003716428s, 4.667121604s, 4.562288202s | Exit 1. The first replay exceeded the budget during Packet 2. No assembly code was reported. |
| One authorized repeat | 4.530084958s, 4.372055696s, 4.189949347s | Exit 0. All three passed in 19.115s including compilation. |

The five-second deadline and all assertions were unchanged. The local
timing miss does not explain the much earlier hosted refusal.
`TestAssemblyDiagnostic` also passed independently.

## Original local verification before the diagnostic extension

Local Linux checks used Go 1.26.12, two workers and umask 0022. Compilation
used disk `GOTMPDIR`. The full package runs used `-exec 'env -u GOTMPDIR'`
for disposable test fixtures. No historical data or accounts were used.

- `python3 -m unittest ops/paper/test_stage2_assemble.py ops/paper/test_stage2_gate.py`
  passed 23 tests in 22.135s. Both the original default invocation and
  the opt-in generation succeeded with an absolute interpreter and
  `env={}`. A missing PATH alone therefore does not explain the CI refusal.
  The negative tests checked stderr byte for byte, including injected
  child errors and canaries. A source comparison found all 18 stages
  and 20 fixed reasons covered by the Go filter.
- `go test -race -p 2 -count=3 -v -run TestTier3BreakevenReplay ./test/shadow_e2e`
  passed. The four workflows together took 3.815s, 3.782s and 3.827s
  after compilation. Each run included all twelve seal refusal controls.
- The complete `test/shadow_e2e` and `test/archcheck` race suites passed
  in 90.838s and 4.009s. The standalone Packet 2 seal verifier passed
  all nine Python tests. All 32 diff-guard fixtures passed.
- Repository-wide build, vet and golangci-lint v2.15.0 passed with zero
  new findings. `git diff --check` and `gofmt -l` were clean.
- `go test -p 2 -exec 'env -u GOTMPDIR' ./...` passed, including the
  complete shadow end-to-end suite in 44.811s.
