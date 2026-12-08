---
type: Specification
title: Offline analytics benchmarks and stress allocation reduction
status: implemented
timestamp: 2026-12-07T00:00:00Z
---

# Scope

Add repeatable Go benchmarks for offline Black-Scholes pricing, supplied
option-position backtest analytics, and Cartesian three-axis scenario stress.
Remove duplicate missing-position string accumulation from four unreported
Greek accumulators. The delta does not change pricing arithmetic, public result
fields, availability counts, missingness, or safety checks, and adds no
dependencies.

# Benchmark workloads

- `BenchmarkCalculate` prices one fixed European call; `BenchmarkImpliedVolatility`
  solves IV for that same call's calculated price.
- `BenchmarkAnalyzeOptionPositions` analyzes eight supplied call/put lots over
  eight seven-day chain snapshots, producing eight portfolio marks with 64
  position marks total.
- `BenchmarkAnalyzeOptionStress3D` uses the existing four-position fixture and
  a 3 × 3 × 2 grid (18 scenarios).
- `BenchmarkAnalyzeOptionStress3DAtExpiration` uses the same fixture with the
  decay axis at 90 days, where three positions reach exact expiration and
  aggregate Greeks are unavailable. This exercises partial coverage in all
  three grid dimensions.

# Measured results

Linux amd64, Go 1.26.8, Intel Core i7-4790K. Each row is five repetitions with
`-benchtime=1s -benchmem`. Values below give the median and observed ns/op range
from those five repetitions; B/op and allocs/op are median values.

| Workload | Before ns/op (range) | After ns/op (range) | Before B/op, allocs/op | After B/op, allocs/op |
| --- | ---: | ---: | ---: | ---: |
| Pricing Calculate | 156.4 (155.7–157.7) | 155.5 (155.5–158.3) | 0, 0 | 0, 0 |
| Pricing IV | 7,028 (6,986–7,060) | 7,022 (6,999–7,098) | 0, 0 | 0, 0 |
| Backtest positions | 518,652 (506,942–557,674) | 508,424 (492,127–523,944) | 25,440, 221 | 25,440, 221 |
| Stress 3D complete | 67,956 (66,120–82,336) | 69,499 (59,037–80,491) | 6,232, 75 | 6,232, 75 |
| Stress 3D at expiration | 80,960 (70,789–87,203) | 62,257 (45,325–63,999) | 12,304, 210 | 8,272, 102 |

The at-expiration case reduced allocation volume by 4,032 bytes/op (32.8%) and
108 allocations/op (51.4%). Its five-run median was lower, with non-overlapping
observed timing ranges. Other workload timing ranges overlap, so no general
pricing, backtest, or stress throughput improvement is claimed.
The backtest baseline ranged from 25,440 to 25,442 B/op; all other per-row
allocation measurements were invariant across repetitions.

## Raw five-run samples

Each entry is `ns/op / B/op / allocs/op`, in the same order as the commands
below. These samples are retained so the medians, ranges, and allocation counts
can be independently checked.

| Workload | Before samples | After samples |
| --- | --- | --- |
| Pricing Calculate | `155.7/0/0, 157.7/0/0, 156.3/0/0, 157.7/0/0, 156.4/0/0` | `155.5/0/0, 155.5/0/0, 156.0/0/0, 155.5/0/0, 158.3/0/0` |
| Pricing IV | `6986/0/0, 7060/0/0, 7059/0/0, 6995/0/0, 7028/0/0` | `7022/0/0, 6999/0/0, 7025/0/0, 7098/0/0, 6999/0/0` |
| Backtest positions | `506942/25442/221, 508109/25440/221, 557674/25440/221, 521523/25440/221, 518652/25440/221` | `506710/25440/221, 523944/25440/221, 512547/25440/221, 508424/25440/221, 492127/25440/221` |
| Stress 3D complete | `67390/6232/75, 72107/6232/75, 82336/6232/75, 67956/6232/75, 66120/6232/75` | `69499/6232/75, 75316/6232/75, 80491/6232/75, 68612/6232/75, 59037/6232/75` |
| Stress 3D at expiration | `83717/12304/210, 70789/12304/210, 87203/12304/210, 80118/12304/210, 80960/12304/210` | `45325/8272/102, 62257/8272/102, 63999/8272/102, 59831/8272/102, 63732/8272/102` |

# Allocation change

For each Greek-unavailable position, the stress evaluator previously appended
the same position ID to missing-ID slices for delta, gamma, theta, vega, and
rho. Only delta coverage is serialized as the shared aggregate-Greeks coverage
list; all five accumulators still track their independent available counts.
The implementation now retains the one reported ID list and the existing
per-position issue record. Exact-expiration regression coverage asserts the
reported Greek coverage count and ID remain unchanged.

# Changed files

- `pkg/pricing/pricing_benchmark_test.go`
- `pkg/backtest/options_analytics_benchmark_test.go`
- `pkg/risk/scenario_stress_benchmark_test.go`
- `pkg/risk/scenario_stress.go`
- `pkg/risk/scenario_stress_test.go`
- `docs/specs/Offline-Analytics-Benchmark-and-Stress-Allocation-Reduction.md`

# Verification

Before measurements were captured at base `bf3c83b3ba78bbb18ddb8f501c4980b9b2286bfa`;
after measurements used the same fixed benchmark inputs and commands after the
allocation change. The before and after benchmark commands were:

- `go test ./pkg/pricing -run=^$ -bench='^Benchmark(Calculate|ImpliedVolatility)$' -benchmem -count=5 -benchtime=1s`
- `go test ./pkg/backtest -run=^$ -bench=^BenchmarkAnalyzeOptionPositions$ -benchmem -count=5 -benchtime=1s`
- `go test ./pkg/risk -run=^$ -bench='^BenchmarkAnalyzeOptionStress3D' -benchmem -count=5 -benchtime=1s`

Full race tests, build, vet, focused and exact-expiration regressions, and
independent review are required on the final source before merge. Hosted exact
head CI and final review receipts are recorded in the pull request.
