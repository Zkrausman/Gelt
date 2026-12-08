// Command black-scholes-demo is a fixed fictional mathematical demonstration.
// It accepts no external numerical inputs, market data or execution interfaces.
package main

import (
	"fmt"
	"io"
	"os"
	"strings"

	"gelt/pkg/pricing"
)

const help = "Usage: black-scholes-demo [--help]\n" +
	"Fixed fictional European model examples only; no numerical operands or data sources.\n"

// writeDiagnostic is best-effort because callers already return a failure
// status; a second output error cannot change that status.
func writeDiagnostic(w io.Writer, message string) {
	_, _ = io.WriteString(w, message)
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		if n, err := io.WriteString(stdout, help); err != nil || n != len(help) {
			return 1
		}
		return 0
	}
	if len(args) != 0 {
		writeDiagnostic(stderr, help)
		return 1
	}
	var b strings.Builder
	fmt.Fprintln(&b, "BLACK–SCHOLES EDUCATIONAL DEMONSTRATION — FIXED FICTIONAL INPUTS ONLY")
	fmt.Fprintln(&b, "European vanilla model; continuous dividend yield, constant annual rate and volatility. No market, contract or execution interpretation.")
	fmt.Fprintln(&b, "Greeks: delta/gamma per underlying unit; vega/rho per absolute 1.0 change; theta per year of elapsed time.")
	for _, sample := range []struct {
		name   string
		in     pricing.Inputs
		target float64
	}{
		{"fictional-call-no-dividend", pricing.Inputs{Option: pricing.Call, Spot: 100, Strike: 100, Years: 1, Rate: 0.05, Volatility: 0.2}, 10.45058357218556678},
		{"fictional-put-continuous-yield", pricing.Inputs{Option: pricing.Put, Spot: 80, Strike: 95, Years: 0.75, Rate: 0.03, DividendYield: 0.02, Volatility: 0.25}, 16.46105672891539585},
		{"fictional-expiry", pricing.Inputs{Option: pricing.Call, Spot: 110, Strike: 100, Rate: 0.05, Volatility: 0.2}, 0},
	} {
		in := sample.in
		result, err := pricing.Calculate(in)
		if err != nil {
			writeDiagnostic(stderr, "demonstration unavailable\n")
			return 1
		}
		fmt.Fprintf(&b, "%s: kind=%s S=%g K=%g T=%g r=%g q=%g sigma=%g\n", sample.name, in.Option, in.Spot, in.Strike, in.Years, in.Rate, in.DividendYield, in.Volatility)
		fmt.Fprintf(&b, "  theoretical value=%.9f\n", result.Price)
		if !result.GreeksAvailable {
			fmt.Fprintln(&b, "  delta=N/A gamma=N/A vega=N/A theta=N/A rho=N/A IV=N/A (exact maturity)")
			continue
		}
		iv, err := pricing.ImpliedVolatility(in, sample.target)
		if err != nil {
			writeDiagnostic(stderr, "demonstration unavailable\n")
			return 1
		}
		fmt.Fprintf(&b, "  delta=%.9f gamma=%.9f vega=%.9f theta=%.9f rho=%.9f\n", result.Delta, result.Gamma, result.Vega, result.Theta, result.Rho)
		fmt.Fprintf(&b, "  fixed fictional target=%.9f model-inverted IV=%.9f\n", sample.target, iv)
	}
	fmt.Fprintln(&b, "Model inversion is not a volatility forecast. Discrete dividends, American exercise, settlement, fees and actual prices are outside scope.")
	if n, err := io.WriteString(stdout, b.String()); err != nil || n != b.Len() {
		writeDiagnostic(stderr, "output unavailable\n")
		return 1
	}
	return 0
}
func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }
