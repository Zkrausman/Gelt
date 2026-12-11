---
type: Specification
title: M15 bounded European pricing library and fixed fictional demonstration
timestamp: 2026-12-07T00:00:00Z
status: implemented
execution_enabled: false
---

## Scope

M15 Part 1 provides `go run ./cmd/black-scholes-demo`, a fixed-input
educational executable. M15 Part 2 extracts its numerical model into the
standalone `gelt/pkg/pricing` Go package. The package exports `OptionType`
(`Call` and `Put`), `Inputs`, `Result`, `Calculate`, `ImpliedVolatility`, and
`ErrModelDomain`. Callers provide numerical assumptions directly; the package
does not fetch market data or connect to providers, brokers, accounts, or order
execution. Its output is a theoretical European model value and local Greeks,
not a trading recommendation.

The demo remains non-operational: it accepts only no arguments or static
`--help`/`-h`, prints two hard-coded fictional positive-time examples and an
exact-maturity example, and has no symbols, files, credentials, portfolio
state, or execution interfaces. It calls `pkg/pricing` without changing its
fixed examples or user-visible output.

Brain R7 `knowledge/wiki/chart-options-library-shortlist.md` identifies Go
standard math as a baseline and specifies limitations of the idealized European
continuous-yield model. The demo uses `math.Erfc`, `math.Exp`, `math.Log` and
`math.Sqrt`, standard Go 1.26.1 only. Gonum is not needed; the repository's
preexisting indirect Gonum v0.8.2 remains unchanged and is not in this demo's
import closure. No module or dependency version changes.

## Mathematical and numerical boundaries

Fixed fictional values are units, not contract or market prices. The continuous
dividend yield `q`, constant annual rate `r`, annual volatility `sigma`, and
remaining model years `T` are mathematical assumptions. The European vanilla
value and local delta, gamma, vega, theta and rho follow the continuous-yield
closed-form model. Vega/rho are per absolute unit change in volatility/rate,
theta is per elapsed model year (negative time-to-maturity derivative), delta
and gamma are underlying-unit derivatives. The model does not establish actual
settlement, early exercise, discrete dividends, adjusted deliverables, fees or
market calibration. At exact maturity report intrinsic value only; IV and all
positive-time Greeks are N/A, including at the strike.

The package admits only finite inputs with call/put, spot and strike in
[0.01, 1e6], zero time or [1e-6, 10] years, rate [-1,1], continuous yield
[0,1], and volatility [0.01,5]. These are API bounds, not operational policy or
claims about general numerical stability. Nonfinite results and negative prices
outside the documented floating-point roundoff envelope below are rejected;
negative prices within the envelope are normalized to zero.
Implied volatility uses bounded bisection over [0.01,5] for at
most 64 iterations, requires an absolute price residual no greater than 1e-10
and vega greater than 1e-6, and rejects targets outside the strict endpoint
price bracket. This is neither external price discovery nor a volatility
forecast. Tolerances are fixed-sample test criteria, not general
error/conditioning bounds.

## Independent numerical reference

For the two fixed samples, Python 3 standard-library `decimal` with 65 digits
was used offline to compute a normal integral via 150 Taylor terms (rather than
Go's Erfc), then centered differences with step 1e-12 for Greeks. Reference
values are rounded to 17 decimal places in `pkg/pricing/pricing_test.go`.
Reproducible reference method for only these small fixed cases:

```python
from decimal import Decimal as D, getcontext
getcontext().prec = 65
pi = D('3.1415926535897932384626433832795028841971693993751058209749445923')
def cdf(x):
    term = total = x
    for n in range(1, 150):
        term *= -x*x/D(2*n)
        total += term/D(2*n+1)
    return D('.5') + total/(2*pi).sqrt()
def price(v, kind):
    s,k,t,r,q,vol = v
    a = ((s/k).ln()+(r-q+vol*vol/2)*t)/(vol*t.sqrt())
    b = a-vol*t.sqrt()
    if kind == 'call':
        return s*(-q*t).exp()*cdf(a)-k*(-r*t).exp()*cdf(b)
    return k*(-r*t).exp()*cdf(-b)-s*(-q*t).exp()*cdf(-a)
for kind, vals in [('call',['100','100','1','.05','0','.2']),
                   ('put',['80','95','.75','.03','.02','.25'])]:
    v = list(map(D, vals)); p = price(v, kind); h = D('1e-12')
    def bump(i,n):
        w = v.copy(); w[i] += h*n; return price(w,kind)
    print(kind, *[f'{x:.17f}' for x in [p,
        (bump(0,1)-bump(0,-1))/(2*h),
        (bump(0,1)+bump(0,-1)-2*p)/(h*h),
        (bump(5,1)-bump(5,-1))/(2*h),
        -(bump(2,1)-bump(2,-1))/(2*h),
        (bump(3,1)-bump(3,-1))/(2*h)]])
```

Changed files: `pkg/pricing/pricing.go`, `pkg/pricing/pricing_test.go`,
`cmd/black-scholes-demo/main.go`, `cmd/black-scholes-demo/main_test.go`, and
this specification. The public API documents its types, units, model
assumptions, domain limits, expiry behavior, and IV inversion limits. Unit tests
check independent reference values, fixed IV targets, continuous-yield parity,
Greek signs and finite differences, valid and invalid domain boundaries,
expiry/near-expiry behavior, and unbracketed or low-vega IV rejection. The demo
test checks its fixed fictional output, static help, and refusal of numerical
operands. No live or external market inputs are used; no module dependencies
were added.

## Verification receipt

Linux amd64, Go 1.26.1: `go build -v ./...`, `go test -race ./...`, and
`go vet ./...` passed. `go doc gelt/pkg/pricing` displays the exported API and
model assumptions. Fixed fictional CLI output and static `--help` smoke checks
passed. `git diff --check` passed. `go.mod` and `go.sum` are unchanged. No
calibration or external library comparison is claimed; the independent decimal
arithmetic reference is the comparison baseline. Repository-level checks were
run with `GOTOOLCHAIN=go1.26.1` on this implementation candidate.

## Numerical edge follow-up

The bounded edge audit found that an accepted deep out-of-the-money call input
could produce a negative subnormal price when its two CDF-weighted terms were
subnormal and rounded in the wrong order. `Calculate` now clamps a negative
price only when it is within this tolerance:

`32 * machine epsilon * (abs(spot term) + abs(strike term)) + 128 * math.SmallestNonzeroFloat64`

Larger negative results remain `ErrModelDomain`. For the reproduced Linux
amd64 case, the negative result was about 60 smallest-subnormal units, within
the explicit 128-unit allowance. This is a bounded floating-point correction,
not a general accuracy guarantee.

The regression covers spot values 99.95, 100, and 100.05 with strike 250, one
year remaining, rate -0.5, dividend yield 0.5, and volatility 0.05. Before the
fix, the spot 100.05 case failed with `outside model domain`; after the fix, all
three return a finite nonnegative price no greater than 1e-12 with positive-time
Greeks available.

The focused regression command failed before the fix at spot 100.05 and passed
afterward:
`GOCACHE=/tmp/gelt-r2-go-cache go test ./pkg/pricing -run TestCalculateAcceptsDeepOutOfTheMoneyCallWithinSupportedDomain -count=1`.

Changed files: `pkg/pricing/pricing.go`, `pkg/pricing/pricing_test.go`, and
this specification. Fresh functional and adversarial delta reviews reported no
blocker or high-severity finding. The first adversarial review suggested
scaling the clamp by the evaluated CDF terms; the remediation did so. The fresh
remediation review retained one low-confidence qualification that the 128-unit
subnormal allowance is conservative; it accepted the reproduced case and
synthetic sweep evidence as support, with no blocker or high-severity finding.

Verification evidence for the follow-up:

- `GOCACHE=/tmp/gelt-r2-go-cache go test ./pkg/pricing ./pkg/backtest -count=1`
  passed.
- Synthetic checks passed: 36,000 bounded Black-Scholes input cases, 3,850 IV
  roundtrips, 4,608 finite-difference Greek checks, and 2,000 deterministic
  multi-leg payoff and valuation cases.
- `GOCACHE=/tmp/gelt-r2-go-cache go vet ./...` passed.
- `GOFLAGS=-buildvcs=false GOCACHE=/tmp/gelt-r2-go-cache go build ./...` passed.
- `GOFLAGS=-buildvcs=false GOCACHE=/tmp/gelt-r2-go-cache go test -race ./...`
  passed on Linux amd64 with Go 1.26.8.
- The plain `GOCACHE=/tmp/gelt-r2-go-cache go test -race ./...` command fails
  only in `cmd/gelt/TestDegradedTelemetryPresentation`: its nested `go build`
  exits because Go cannot obtain VCS status in this checkout. The same test and
  complete suite pass with build VCS stamping disabled; no `cmd/gelt` files
  changed.
- `git diff --check` passed. Exact-head CI is pending the PR.

## Deterministic bounded-property coverage follow-up

`pkg/pricing/bounded_properties_test.go` adds a deterministic grid over 8,640
positive-time combinations from the documented bounds. It asserts finite call
and put prices and Greeks, operand-scaled continuous-yield put-call price
parity, and call/put delta, gamma, vega, theta and rho parity. The tolerance
scales with the gross terms so cancellation does not become a false failure.
No pricing formula defect was reproduced in this slice, so production pricing
code is unchanged.

Focused verification passed:
`go test -p 1 ./pkg/pricing -run 'TestBoundedPutCallParityAndFiniteGreeks|TestBoundedVerticalAndCondorPayoffsMatchKnotExtrema' -count=1`.
`git diff --check` passed. Hosted CI passed on code head
`d438361ee18da1c4afbd2b9530a19854c641336c` (run 48362664317): lint,
vulnerability check, build, tests, bounded numerical fuzz targets, and vet.
Fresh functional and adversarial reviews of that code head reported no
blocker/high findings. This closeout update requires final exact-head review and
verification before merge.

## No-arbitrage bounds and IV monotonicity follow-up

`pkg/pricing/bounded_properties_test.go` now checks the discounted European
call and put lower and upper price bounds on the same 8,640-point deterministic
input grid used for parity and finite-Greek invariants. The assertions use a
scale-aware floating-point tolerance based on the price and discounted
underlying/strike terms.

`TestBoundedImpliedVolatilityMonotonicity` checks four moderate call/put
moneyness cases at six increasing volatilities. For each case, it verifies
that model premiums rise, recovered implied volatility rises with the target
premium, and the recovered value stays within `1e-7` of the generating
volatility. No pricing implementation defect was reproduced; production
pricing code remains unchanged.

Changed files in this follow-up: `pkg/pricing/bounded_properties_test.go` and
this specification. Focused verification passed:

- `go test -p 1 ./pkg/pricing -run 'TestBoundedPutCallParityAndFiniteGreeks|TestBoundedImpliedVolatilityMonotonicity' -count=1`
- `go test -p 1 ./pkg/pricing -count=1`
- `git diff --check`

Hosted exact-head CI and fresh functional/adversarial review are delivery gates
for the follow-up PR.

## Subnormal clamp-boundary regression follow-up

The existing deep-tail tests checked successful pricing and fail-closed output,
but did not prove which side of the documented roundoff envelope each fixture
exercised. `TestCalculateClampsNegativeCallOnlyWithinCDFRoundoffEnvelope`
reconstructs the raw CDF-weighted terms for the accepted 100.05 case, asserts
that its raw price is negative but inside the envelope, and requires
`Calculate` to clamp it to exactly zero. `TestCalculateNumericalTailErrorFailsClosed`
now asserts that its separate raw negative is outside the envelope before
requiring `ErrModelDomain`.

Changed files: `pkg/pricing/pricing_test.go`,
`pkg/pricing/pricing_fuzz_test.go`, this specification, and
`docs/specs/Historical-Numerical-Correctness-Coverage.md`. Production pricing
behavior is unchanged.

Focused verification passed:
`go test -p 1 ./pkg/pricing -run 'TestCalculate(ClampsNegativeCallOnlyWithinCDFRoundoffEnvelope|NumericalTailErrorFailsClosed|AcceptsDeepOutOfTheMoneyCallWithinSupportedDomain)$' -count=1`.
`git diff --check` passed. Hosted exact-head CI and fresh independent review
are delivery gates for this follow-up.

## Non-finite structure-market regression follow-up

`validStructureMarket` rejects non-finite spot, maturity, rate, and dividend
yield values, but the existing structure tests exercised only a NaN rate.
`TestAnalyzeStructureRejectsNonFiniteMarketFields` adds deterministic NaN,
positive-infinity, and negative-infinity cases for every market field. Each
case requires `ErrModelDomain` and an empty analysis result, so invalid inputs
cannot leak partial model or payoff output. This is test coverage only; pricing
implementation remains unchanged.

Focused verification passed:

- `go test -p 1 ./pkg/pricing -run '^TestAnalyzeStructureRejectsNonFiniteMarketFields$' -count=1`
- `go test -p 1 ./pkg/pricing -count=1`
- `git diff --check`

Hosted exact-head CI and fresh functional/adversarial reviews are required for
this follow-up.

## Bounded Greek sign and delta-range regression follow-up

The existing 8,640-point deterministic pricing sweep asserted that each Greek
was finite and that call/put sensitivities satisfied parity. It now also checks
the model's sign and range invariants across the full bounded grid: call delta
lies between zero and the dividend-discounted spot factor, put delta lies
between its negative and zero, gamma and vega are nonnegative, call rho is
nonnegative, and put rho is nonpositive. Delta bounds use the existing
scale-aware property tolerance. These assertions extend coverage beyond the
single reference case without changing production formulas.

Changed files: `pkg/pricing/bounded_properties_test.go` and this specification.
Focused verification command:

```text
go test -p 1 ./pkg/pricing -run '^TestBoundedPutCallParityAndFiniteGreeks$' -count=1
```

Exact-head hosted CI and independent review remain delivery gates.
