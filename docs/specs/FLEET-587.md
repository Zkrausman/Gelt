---
ticket: FLEET-587
scope: offline risk decision arithmetic
activation: false
---

# Exact position limits and volatility sizing

- `pkg/risk/risk.go` compares position percentage points before rounding
  for display. Equality passes. A zero portfolio still skips this check.
  Adaptive stop overrides use the first finite positive value in symbol,
  asset class, then configured default order. Otherwise the original
  class stop applies. Profit targets and class names are unchanged.
- `pkg/risk/vol_sizer.go` uses exact fractional cents for per-unit loss,
  scaled baseline budget and loss cap. It divides the smaller budget by
  current ATR, then floors the positive rational with integer division.
  Invalid inputs and results outside the platform int range return zero.
- `pkg/risk/risk_test.go` and `pkg/risk/vol_sizer_test.go` exercise the
  boundaries and precedence using synthetic inputs. Tests disable webhook
  delivery and use explicit defaults without loading operator settings.

Public signatures stay unchanged. Exact arithmetic starts at the shortest
round-trip decimal representation of each supplied float via money.Ratio.
It cannot recover precision already lost upstream. Neither breaker changed.

## Offline verification

At `46850c302778ec75a049839a1fb343caf18dd53b`, the architecture checker
reported 61 M2 findings. The candidate reports **44**, removing one
position comparison, twelve adaptive stop comparisons and four sizing
findings. Both runs had 12 existing islands and zero new islands.

```sh
go test -v -count=1 ./test/archcheck/...
go test -p 2 -count=1 ./pkg/risk/... ./test/shadow_e2e/...
```

Both commands and the focused race suite passed with sockets blocked.
Compiler scratch stayed on disk. The test binaries ran with GOTMPDIR
unset so sync-heavy fixtures used private temporary storage under /tmp.
With base 100 and both ATRs 0.12, cap 4.4399999999999995 previously
allowed 37 and now yields 36. Cap 4.44 yields 37. The former percentage
calculation rejected 0.07 of 1 at a 7% limit. Exact equality now passes
and the next representable larger amount is rejected.
