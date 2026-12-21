---
ticket: FLEET-555
scope: offline Go functional tests
status: candidate
---

# Exact arithmetic and parser invariants

All additions are tests or documentation. The suite uses only Go and
existing repository packages. It supplies synthetic inputs without invoking
a service, replay runner, broker or account.

## Changed files

- `internal/proptest/money_test.go` compares Parse, Add, Sub, Mul, nonzero
  Quo, Fixed and JSON recovery against exact rational arithmetic. The
  [findings report](../reports/fuzz-findings.md) records the recurring
  fraction exception and the private renderer coverage gap.
- `internal/proptest/compile_test.go` exercises the v1 method
  `rules.Registry.Compile` with a fresh registry per input, plus CompileV4,
  CompileDaily and CompileDailyV3. It reads the existing inert BTC fixture.
- `internal/proptest/bars_test.go` adapts JSON and CSV lines with Go's
  standard library, normalizes RFC3339 timestamps to UTC and checks
  `offlinefixture.CheckSpotBars` with fixed five-minute windows. Seeds
  include leap day, the US spring DST transition, a future bar, inverted
  bounds and negative price or volume.
- `internal/proptest/properties_test.go` runs 10,000 seeded cases per
  property. A synthetic average-cost book checks nonnegative cash and
  quantity and exact cash plus basis against initial cash plus realized
  P&L after every step. A second simulation reuses identical signed fills
  and marks at 25 and 50 bp with zero allowed dust. The third compares
  two-place display against rational rounding. These models exercise
  Decimal arithmetic and make no claim about production execution.
- `docs/reports/fuzz-findings.md` and this spec record scope and evidence.

## Limits

DynamicStrategyDefinition unmarshalling is excluded from this run.
The compiler targets do not establish coverage of that decoder.
Zero is tested as a numerator and an input to the other operations.
Decimal.Quo delegates to big.Rat.Quo, whose documented domain excludes
zero divisors. No panic recovery masks failures on valid inputs.

## Reproduction

Run from the checkout root with Go 1.26.12 and two workers.

```sh
export GOMAXPROCS=2 GOFLAGS=-p=2
go test -p 2 ./internal/proptest/...
for target in FuzzMoney FuzzRules FuzzCompileV4 FuzzCompileDailyV2 FuzzCompileDailyV3 FuzzOHLCV
do
  go test -fuzz="$target" -fuzztime=5s ./internal/proptest/... || exit 1
done
```

The uncached package run passed locally in 6.148 seconds (7.958 seconds
wall time). All six five-second campaigns passed locally. Existing
`go test -count=1 ./pkg/server -run '^TestCobalt'` also passed.
These bounded runs cannot establish general panic freedom or CI timing.
See the PR for final commit, gate and review receipts.
