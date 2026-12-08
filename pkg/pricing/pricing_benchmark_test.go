package pricing

import "testing"

var pricingBenchmarkResult Result
var pricingBenchmarkVolatility float64

func BenchmarkCalculate(b *testing.B) {
	in := Inputs{Option: Call, Spot: 100, Strike: 105, Years: 0.75, Rate: 0.035, DividendYield: 0.012, Volatility: 0.27}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		result, err := Calculate(in)
		if err != nil {
			b.Fatal(err)
		}
		pricingBenchmarkResult = result
	}
}

func BenchmarkImpliedVolatility(b *testing.B) {
	in := Inputs{Option: Call, Spot: 100, Strike: 105, Years: 0.75, Rate: 0.035, DividendYield: 0.012, Volatility: 0.27}
	target, err := Calculate(in)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		volatility, err := ImpliedVolatility(in, target.Price)
		if err != nil {
			b.Fatal(err)
		}
		pricingBenchmarkVolatility = volatility
	}
}
