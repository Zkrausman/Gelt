---
ticket: FLEET-609
base: 1ab4050dfcd81ab7474caa2cf6b4e224709175d4
scope: Tier 1 offline synthetic Go tests
activation: false
---

# Regime, macro and portfolio edge tests

The three new test files exercise the public APIs using fixed synthetic
inputs and a temporary matrix file. Production code and existing tests
are unchanged.

| File | New tests | Named subtests |
| --- | ---: | ---: |
| `pkg/regime/edge_test.go` | 2 | 6 |
| `pkg/macro/edge_test.go` | 3 | 0 |
| `pkg/portfolio/edge_test.go` | 3 | 6 |
| Total | 8 | 12 |

## Observed contracts

- `EvaluateCausal` counts completed observations. Empty or sparse histories
  below warmup have zero size. A bar one nanosecond short of completion
  remains excluded. Gaps are allowed, overlapping bars fail and constant
  prices classify as chop. Three repeated evaluations return identical
  decisions without modifying the input.
- `Lagged.AsOf` requires both the observation date and the publication time.
  Changing a future revision and a preannounced future observation leaves
  earlier decisions unchanged. The values diverge at their respective
  boundaries. Stress includes equality. The maximum age is inclusive and
  measured from the observation date.
- `ReadRegimeMatrix` rejects empty, truncated and ill-typed content.
  An empty JSON object decodes to zero values. The neutral fallback
  applies to a missing file.
- `PlanDrift` skips both exact band edges. A target change of 10⁻²¹
  beyond either edge trades. Zero equity fails. A single fully allocated
  asset requires no further trade. With zero costs, weights of 1/6 and
  2/3 plus a 1/6 cash reserve conserve all 120 units of equity. Reversing
  the input preserves the exact sale-before-purchase plan. Exceeding the
  allocation limit by 10⁻²¹ fails.

## Verification

Run from the checkout root. The first command counts the added tests
separately from existing coverage.

```sh
go test -p 2 -count=1 -json -run '^TestEdge' ./pkg/regime/... ./pkg/macro/... ./pkg/portfolio/...
go test -p 2 -race -count=1 ./pkg/regime/... ./pkg/macro/... ./pkg/portfolio/...
go test -count=1 ./test/archcheck/...
```

The focused run passed all eight tests and twelve subtests. Verbose
archcheck reported M1=0, W=0, 17=0 and no new islands. Reachability
remained 35/47 with 12 existing islands.
