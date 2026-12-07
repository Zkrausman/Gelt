// Package pricing implements a bounded European Black-Scholes model for
// fictional or otherwise caller-supplied numerical inputs. It does not fetch
// market data, calibrate volatility, value American exercise, or provide
// trading or execution decisions.
//
// Calculate uses continuous dividend yield, a constant continuously
// compounded annual risk-free rate, annualized volatility, and time in years.
// Delta and gamma are per underlying unit; vega and rho are per absolute 1.0
// change in volatility and rate; theta is the negative derivative with
// respect to remaining time, per model year. At exact maturity, Calculate
// returns intrinsic value and marks all Greeks unavailable.
//
// The supported domain is intentionally bounded: spot and strike are in
// [0.01, 1e6], time is zero or in [1e-6, 10] years, rate is in [-1, 1],
// continuous dividend yield is in [0, 1], and volatility is in [0.01, 5].
// These bounds are API input limits, not claims about general model accuracy
// or conditioning. ImpliedVolatility searches only [0.01, 5] by bisection and
// rejects targets outside the strict price bracket or solutions with very low
// vega.
package pricing

import (
	"errors"
	"math"
)

const (
	minVolatility = 0.01
	maxVolatility = 5.0
)

// ErrModelDomain reports an invalid input, an unbracketed implied-volatility
// target, or a model result outside the supported model domain.
var ErrModelDomain = errors.New("outside model domain")

// OptionType identifies a European vanilla option.
type OptionType string

const (
	// Call is a European call option.
	Call OptionType = "call"
	// Put is a European put option.
	Put OptionType = "put"
)

// Inputs contains the numerical assumptions for a European vanilla option.
// Volatility is an annualized decimal (for example, 0.2 means 20%). Years is
// the time to maturity in years, and DividendYield is continuous and annual.
type Inputs struct {
	Option        OptionType
	Spot          float64
	Strike        float64
	Years         float64
	Rate          float64
	DividendYield float64
	Volatility    float64
}

// Result contains a theoretical option value and its local sensitivities.
// Vega and rho are per 1.0 absolute change, not per percentage point. Theta
// is per year of elapsed model time. GreeksAvailable is false at exact
// maturity, where only intrinsic value is returned.
type Result struct {
	Price           float64
	Delta           float64
	Gamma           float64
	Vega            float64
	Theta           float64
	Rho             float64
	GreeksAvailable bool
}

func finite(v float64) bool { return !math.IsInf(v, 0) && !math.IsNaN(v) }

func validInput(in Inputs) bool {
	for _, v := range []float64{in.Spot, in.Strike, in.Years, in.Rate, in.DividendYield, in.Volatility} {
		if !finite(v) {
			return false
		}
	}
	return (in.Option == Call || in.Option == Put) &&
		in.Spot >= 0.01 && in.Spot <= 1e6 && in.Strike >= 0.01 && in.Strike <= 1e6 &&
		(in.Years == 0 || (in.Years >= 1e-6 && in.Years <= 10)) &&
		in.Rate >= -1 && in.Rate <= 1 && in.DividendYield >= 0 && in.DividendYield <= 1 &&
		in.Volatility >= minVolatility && in.Volatility <= maxVolatility
}

func normalCDF(x float64) float64 { return 0.5 * math.Erfc(-x/math.Sqrt2) }
func normalPDF(x float64) float64 { return math.Exp(-0.5*x*x) / math.Sqrt(2*math.Pi) }

// Calculate returns the European Black-Scholes theoretical value and Greeks.
// It rejects nonfinite values and inputs outside the package's documented
// bounded domain. At exact maturity it returns intrinsic value with
// GreeksAvailable false; positive-time Greeks are not defined by this API at
// expiry.
func Calculate(in Inputs) (Result, error) {
	if !validInput(in) {
		return Result{}, ErrModelDomain
	}
	if in.Years == 0 {
		if in.Option == Call {
			return Result{Price: math.Max(in.Spot-in.Strike, 0)}, nil
		}
		return Result{Price: math.Max(in.Strike-in.Spot, 0)}, nil
	}
	s, k, t, r, q, v := in.Spot, in.Strike, in.Years, in.Rate, in.DividendYield, in.Volatility
	rootT := math.Sqrt(t)
	d1 := (math.Log(s/k) + (r-q+v*v/2)*t) / (v * rootT)
	d2 := d1 - v*rootT
	sd, kd := math.Exp(-q*t), math.Exp(-r*t)
	pdf := normalPDF(d1)
	result := Result{GreeksAvailable: true}
	result.Gamma = sd * pdf / (s * v * rootT)
	result.Vega = s * sd * pdf * rootT
	decay := -s * sd * pdf * v / (2 * rootT)
	var priceOperandScale float64
	if in.Option == Call {
		spotTerm, strikeTerm := s*sd*normalCDF(d1), k*kd*normalCDF(d2)
		result.Price = spotTerm - strikeTerm
		priceOperandScale = math.Abs(spotTerm) + math.Abs(strikeTerm)
		result.Delta = sd * normalCDF(d1)
		result.Theta = decay - r*k*kd*normalCDF(d2) + q*s*sd*normalCDF(d1)
		result.Rho = k * t * kd * normalCDF(d2)
	} else {
		strikeTerm, spotTerm := k*kd*normalCDF(-d2), s*sd*normalCDF(-d1)
		result.Price = strikeTerm - spotTerm
		priceOperandScale = math.Abs(strikeTerm) + math.Abs(spotTerm)
		result.Delta = -sd * normalCDF(-d1)
		result.Theta = decay + r*k*kd*normalCDF(-d2) - q*s*sd*normalCDF(-d1)
		result.Rho = -k * t * kd * normalCDF(-d2)
	}
	for _, v := range []float64{result.Price, result.Delta, result.Gamma, result.Vega, result.Theta, result.Rho} {
		if !finite(v) {
			return Result{}, ErrModelDomain
		}
	}
	if result.Price < 0 {
		// In the extreme tails, CDF terms can underflow to subnormals and
		// round in the wrong order. Preserve the nonnegative option-price
		// invariant within the CDF-weighted operands' roundoff envelope, with a
		// subnormal allowance; larger negatives still indicate an invalid result.
		roundoff := 32*(math.Nextafter(1, 2)-1)*priceOperandScale + 128*math.SmallestNonzeroFloat64
		if result.Price < -roundoff {
			return Result{}, ErrModelDomain
		}
		result.Price = 0
	}
	return result, nil
}

// ImpliedVolatility finds the volatility whose model price matches targetPrice.
// It uses at most 64 bisection steps on [0.01, 5], requires the target to lie
// strictly between the endpoint prices, and accepts convergence only when the
// absolute price residual is at most 1e-10 and vega exceeds 1e-6. These fixed
// limits do not imply accuracy in ill-conditioned regimes.
func ImpliedVolatility(in Inputs, targetPrice float64) (float64, error) {
	if !validInput(in) || in.Years == 0 || !finite(targetPrice) || targetPrice <= 0 {
		return 0, ErrModelDomain
	}
	lo, hi := minVolatility, maxVolatility
	in.Volatility = lo
	low, err := Calculate(in)
	if err != nil {
		return 0, err
	}
	in.Volatility = hi
	high, err := Calculate(in)
	if err != nil {
		return 0, err
	}
	if !(low.Price < targetPrice && targetPrice < high.Price) {
		return 0, ErrModelDomain
	}
	for i := 0; i < 64; i++ {
		mid := (lo + hi) / 2
		in.Volatility = mid
		result, err := Calculate(in)
		if err != nil {
			return 0, err
		}
		if math.Abs(result.Price-targetPrice) <= 1e-10 && result.Vega > 1e-6 {
			return mid, nil
		}
		if result.Price < targetPrice {
			lo = mid
		} else {
			hi = mid
		}
	}
	return 0, ErrModelDomain
}
