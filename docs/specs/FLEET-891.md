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

The gate rejects dot-prefixed path components. Private readers also check
ancestor permissions, so even a private leaf beneath a group-writable
non-sticky directory can fail. The output publisher creates the destination
exclusively. An existing directory is invalid. Nested Python producers use
`sys.executable`. The replay supplies an absolute interpreter and a fixed
system search path to the assembler, independent of the caller's PATH.
These are fixture constraints. The CI stderr did not identify which check
failed.

## Changed files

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

## Verification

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
