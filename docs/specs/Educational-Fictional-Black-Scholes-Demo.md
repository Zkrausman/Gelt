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
[0,1], and volatility [0.01,1]. These are API bounds, not operational policy or
claims about general numerical stability. Negative or nonfinite model results
are rejected. Implied volatility uses bounded bisection over [0.01,1] for at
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
