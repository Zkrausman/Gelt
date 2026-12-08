package risk

import "testing"

var optionStressBenchmarkResult OptionStressReport

func BenchmarkAnalyzeOptionStress3D(b *testing.B) {
	input := optionStressFixture()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		report, err := AnalyzeOptionStress(input)
		if err != nil {
			b.Fatal(err)
		}
		optionStressBenchmarkResult = report
	}
}

func BenchmarkAnalyzeOptionStress3DAtExpiration(b *testing.B) {
	input := optionStressFixture()
	input.Grid.DecayDays = []float64{90}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		report, err := AnalyzeOptionStress(input)
		if err != nil {
			b.Fatal(err)
		}
		optionStressBenchmarkResult = report
	}
}
