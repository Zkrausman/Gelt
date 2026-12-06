// Command black-scholes-demo is a fixed fictional mathematical demonstration.
// It accepts no external numerical inputs, market data or execution interfaces.
package main

import (
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"strings"
)

const (
	minDemoVol = 0.01
	maxDemoVol = 1.0
)

var errDemoInput = errors.New("outside educational model domain")

type modelInput struct {
	kind                      string
	spot, strike, years, rate float64
	yield, volatility         float64
}

type modelResult struct {
	price, delta, gamma, vega, theta, rho float64
	greeksAvailable                       bool
}

func finite(v float64) bool { return !math.IsInf(v, 0) && !math.IsNaN(v) }

func validInput(in modelInput) bool {
	for _, v := range []float64{in.spot, in.strike, in.years, in.rate, in.yield, in.volatility} {
		if !finite(v) {
			return false
		}
	}
	return (in.kind == "call" || in.kind == "put") &&
		in.spot >= 0.01 && in.spot <= 1e6 && in.strike >= 0.01 && in.strike <= 1e6 &&
		(in.years == 0 || (in.years >= 1e-6 && in.years <= 10)) &&
		in.rate >= -1 && in.rate <= 1 && in.yield >= 0 && in.yield <= 1 &&
		in.volatility >= minDemoVol && in.volatility <= maxDemoVol
}

func normalCDF(x float64) float64 { return 0.5 * math.Erfc(-x/math.Sqrt2) }
func normalPDF(x float64) float64 { return math.Exp(-0.5*x*x) / math.Sqrt(2*math.Pi) }

// evaluate is private to the demonstration. At exact maturity only the
// intrinsic payoff is reported: positive-time sensitivities are unavailable.
func evaluate(in modelInput) (modelResult, error) {
	if !validInput(in) {
		return modelResult{}, errDemoInput
	}
	if in.years == 0 {
		if in.kind == "call" {
			return modelResult{price: math.Max(in.spot-in.strike, 0)}, nil
		}
		return modelResult{price: math.Max(in.strike-in.spot, 0)}, nil
	}
	s, k, t, r, q, v := in.spot, in.strike, in.years, in.rate, in.yield, in.volatility
	rootT := math.Sqrt(t)
	d1 := (math.Log(s/k) + (r-q+v*v/2)*t) / (v * rootT)
	d2 := d1 - v*rootT
	sd, kd := math.Exp(-q*t), math.Exp(-r*t)
	pdf := normalPDF(d1)
	result := modelResult{greeksAvailable: true}
	result.gamma = sd * pdf / (s * v * rootT)
	result.vega = s * sd * pdf * rootT
	decay := -s * sd * pdf * v / (2 * rootT)
	if in.kind == "call" {
		result.price = s*sd*normalCDF(d1) - k*kd*normalCDF(d2)
		result.delta = sd * normalCDF(d1)
		result.theta = decay - r*k*kd*normalCDF(d2) + q*s*sd*normalCDF(d1)
		result.rho = k * t * kd * normalCDF(d2)
	} else {
		result.price = k*kd*normalCDF(-d2) - s*sd*normalCDF(-d1)
		result.delta = -sd * normalCDF(-d1)
		result.theta = decay + r*k*kd*normalCDF(-d2) - q*s*sd*normalCDF(-d1)
		result.rho = -k * t * kd * normalCDF(-d2)
	}
	for _, v := range []float64{result.price, result.delta, result.gamma, result.vega, result.theta, result.rho} {
		if !finite(v) {
			return modelResult{}, errDemoInput
		}
	}
	if result.price < 0 {
		return modelResult{}, errDemoInput
	}
	return result, nil
}

// invertFictionalPrice uses a bounded bisection experiment. It refuses an
// unbracketed or boundary target and does not extrapolate or claim accuracy in
// low-vega regimes. The CLI supplies only hard-coded reference targets.
func invertFictionalPrice(in modelInput, target float64) (float64, error) {
	if !validInput(in) || in.years == 0 || !finite(target) || target <= 0 {
		return 0, errDemoInput
	}
	lo, hi := minDemoVol, maxDemoVol
	in.volatility = lo
	low, err := evaluate(in)
	if err != nil {
		return 0, err
	}
	in.volatility = hi
	high, err := evaluate(in)
	if err != nil {
		return 0, err
	}
	if !(low.price < target && target < high.price) {
		return 0, errDemoInput
	}
	for i := 0; i < 64; i++ {
		mid := (lo + hi) / 2
		in.volatility = mid
		result, err := evaluate(in)
		if err != nil {
			return 0, err
		}
		if math.Abs(result.price-target) <= 1e-10 && result.vega > 1e-6 {
			return mid, nil
		}
		if result.price < target {
			lo = mid
		} else {
			hi = mid
		}
	}
	return 0, errDemoInput
}

const help = "Usage: black-scholes-demo [--help]\n" +
	"Fixed fictional European model examples only; no numerical operands or data sources.\n"

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		if n, err := io.WriteString(stdout, help); err != nil || n != len(help) {
			return 1
		}
		return 0
	}
	if len(args) != 0 {
		fmt.Fprint(stderr, help)
		return 1
	}
	var b strings.Builder
	fmt.Fprintln(&b, "BLACK–SCHOLES EDUCATIONAL DEMONSTRATION — FIXED FICTIONAL INPUTS ONLY")
	fmt.Fprintln(&b, "European vanilla model; continuous dividend yield, constant annual rate and volatility. No market, contract or execution interpretation.")
	fmt.Fprintln(&b, "Greeks: delta/gamma per underlying unit; vega/rho per absolute 1.0 change; theta per year of elapsed time.")
	for _, sample := range []struct {
		name   string
		in     modelInput
		target float64
	}{
		{"fictional-call-no-dividend", modelInput{"call", 100, 100, 1, 0.05, 0, 0.2}, 10.45058357218556678},
		{"fictional-put-continuous-yield", modelInput{"put", 80, 95, 0.75, 0.03, 0.02, 0.25}, 16.46105672891539585},
		{"fictional-expiry", modelInput{"call", 110, 100, 0, 0.05, 0, 0.2}, 0},
	} {
		in := sample.in
		result, err := evaluate(in)
		if err != nil {
			fmt.Fprintln(stderr, "demonstration unavailable")
			return 1
		}
		fmt.Fprintf(&b, "%s: kind=%s S=%g K=%g T=%g r=%g q=%g sigma=%g\n", sample.name, in.kind, in.spot, in.strike, in.years, in.rate, in.yield, in.volatility)
		fmt.Fprintf(&b, "  theoretical value=%.9f\n", result.price)
		if !result.greeksAvailable {
			fmt.Fprintln(&b, "  delta=N/A gamma=N/A vega=N/A theta=N/A rho=N/A IV=N/A (exact maturity)")
			continue
		}
		iv, err := invertFictionalPrice(in, sample.target)
		if err != nil {
			fmt.Fprintln(stderr, "demonstration unavailable")
			return 1
		}
		fmt.Fprintf(&b, "  delta=%.9f gamma=%.9f vega=%.9f theta=%.9f rho=%.9f\n", result.delta, result.gamma, result.vega, result.theta, result.rho)
		fmt.Fprintf(&b, "  fixed fictional target=%.9f model-inverted IV=%.9f\n", sample.target, iv)
	}
	fmt.Fprintln(&b, "Model inversion is not a volatility forecast. Discrete dividends, American exercise, settlement, fees and actual prices are outside scope.")
	if n, err := io.WriteString(stdout, b.String()); err != nil || n != b.Len() {
		fmt.Fprintln(stderr, "output unavailable")
		return 1
	}
	return 0
}
func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }
