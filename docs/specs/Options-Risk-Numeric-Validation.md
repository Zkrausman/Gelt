---
type: specification
title: "🔒 Finite options risk validation"
description: Fail closed on invalid numeric option-risk inputs and limits.
status: implemented
timestamp: 2026-12-09T00:00:00Z
---

# 🔒 Finite options risk validation

## 🎯 What

`OptionsRiskLimits.ValidateOptionTrade` rejects invalid limits and option-risk
inputs before comparing premiums or implied volatility. Premium and dollar
limits must be finite and positive. Implied volatility and its maximum must be
finite and nonnegative. Minimum DTE must be nonnegative and the contract-count
limit must be positive.

## ⚠️ Risk

Comparisons with NaN are false, so NaN premium, volatility, or limits could
bypass the prior upper-bound checks. Negative premiums and volatility could
also pass those checks.

## 🛡️ Solution

Validate the numerical domains before calculating total contract cost or
applying the existing quantity, premium, DTE, and volatility bounds. The
computed total cost must also remain finite; overflow returns a distinct
diagnostic from an ordinary premium-cap violation. Deterministic regressions
cover negative, NaN, and infinite inputs, overflow, and invalid configured
limits.

## Changed files

- `pkg/options/options.go`
- `pkg/options/options_test.go`
- `docs/specs/Options-Risk-Numeric-Validation.md`

## Verification evidence

- Before the fix, `go test -p 2 ./pkg/options -run 'TestValidateOptionTradeRejects' -count=1` failed for negative/NaN premium, negative/NaN volatility, and invalid numeric limits.
- After the fix, `go test -p 2 ./pkg/options -count=1` passed.
- `git diff --check` passed.

The focused code audit found no unexported production helper that was
demonstrably dead. The exported `ValidateOptionTrade` and limit constructors
were retained as package API even though current in-repository production code
does not call this legacy validator.
