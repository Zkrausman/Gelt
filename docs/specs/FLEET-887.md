---
ticket: FLEET-887
issue: https://github.com/Zkrausman/Gelt/issues/781
base: 10da1e2a192666dc51cfbfcd40b823064014488c
evidence: synthetic
route: ROUTE_SHADOW_ONLY
tier3_locked: true
live_allocated: false
options_live_unlock_usd: "2500.00"
---

# Exact debit vertical bounds

`pricing.VerifyDebitVertical` checks a constructed pair using only the
standard library and `gelt/internal/money`. It takes no account or market
data connection. Every request for live allocation fails, regardless of
size. The unlock amount is descriptive. Errors wrap `ErrInvalidStructure`
and return an empty result which callers must discard.

## Entry and forced close

The two legs must have the same root, UTC expiration date, option type
and explicit multiplier. The long holds +N contracts and the short −N.
Both N and multiplier M must be in 1–10,000. Strikes and bids must be
positive, asks at least bids and the natural close (long bid minus short
ask) nonnegative. Calls buy the lower strike and puts the higher strike.

Entry and expiry use YYYY-MM-DD. Require 14–45 calendar days to expiry
and `2 <= close_dte < entry_dte`. At each observation call
`bounds.MustFlatten(remainingDTE, final)`. It requires closing at the first
observation at or below the threshold or the final observation if earlier.
The predicate never executes a trade or invents a fill.

## Whole-position USD bounds

Let S = N × M shares and f be the nonnegative fee per leg per contract
on each side. All arithmetic uses exact decimals, including recurring
quotients. No rounding occurs before validation.

| Quantity | Formula |
| --- | --- |
| Width W | S × absolute strike difference |
| Natural debit D | S × (long ask − short bid), strictly between 0 and W |
| Entry fees E and total fees F | 2 × N × f and 4 × N × f |
| MaxLoss | D + E, the loss of the entry outlay |
| RoundTripCost R | D + F, including the two closing fees even at zero exit credit |
| MaxGain | W − R, required to be positive |
| BreakEven per share | Long strike + R / S for calls or long strike − R / S for puts |

Gross intrinsic payoff ranges from zero at the long strike to W at the
short strike. Subtract R to get the round-trip range from −R to MaxGain.
A positive upper bound alone says nothing about expected return. The
intrinsic breakeven is analytical. Actual pre-expiry quotes can differ.

## Files and synthetic evidence

- `pkg/pricing/debit_vertical_bounds.go` implements the checks and bounds.
- `pkg/pricing/debit_vertical_bounds_test.go` covers malformed pairs,
  calendar boundaries, decimal overflow, tiny widths and fee saturation.
- `pkg/options/vertical_guard_test.go` compares both rights with
  SpreadCalibration and evaluates each leg independently at breakeven,
  strike endpoints and additional spots across sizes and multipliers.
- `docs/specs/FLEET-887.md` records this contract and the test results.

For one synthetic 100-share contract with long strike 100, width 5 per
share, debit 2 per share and f = 0.65, the tests returned W = 500,
D = 200, E = 1.30, F = 2.60, MaxLoss = 201.30, R = 202.60 and
MaxGain = 297.40. Breakeven was 102.026 for the 105 call wing and 97.974
for the 95 put wing. A fee of 75 exhausted the gain and failed. A fee
of 74.99999999999999999 left exactly 0.00000000000000004.

Go 1.26.12 verification passed on the approved base.

- `go test -race -p 2 -count=1 -run '^TestDebitVertical' ./pkg/pricing ./pkg/options`
  took 1.024s and 1.021s.
- `go test -race -p 2 ./pkg/pricing/... ./pkg/options/... ./test/archcheck/...`
  took 1.064s, 1.035s, 1.024s (offlinefixture) and 6.219s (architecture).
- `go test -race -p 2 ./internal/options/...` passed in 8.459s.
- Repository-wide vet and build passed. Scoped golangci-lint reported zero new findings.
