package backtest

import (
	"fmt"
	"math"
	"testing"
	"time"

	"gelt/pkg/pricing"
)

var optionAnalyticsBenchmarkResult OptionAnalyticsResult

func optionAnalyticsBenchmarkInput() OptionAnalyticsInput {
	start := time.Date(2026, time.January, 2, 15, 0, 0, 0, time.UTC)
	expiration := start.Add(180 * 24 * time.Hour)
	strikes := []float64{85, 90, 95, 100, 105, 110, 115, 120}
	positions := make([]OptionAnalyticsPosition, 0, len(strikes))
	snapshots := make([]OptionChainSnapshot, 0, 8)
	for index, strike := range strikes {
		option := pricing.Call
		quantity := int64(1)
		if index%2 == 1 {
			option = pricing.Put
			quantity = -1
		}
		contract := OptionAnalyticsContract{
			ID: fmt.Sprintf("bench-%02d", index), Underlying: "FICT", Type: option,
			Strike: strike, Expiration: expiration, Multiplier: 100,
		}
		positions = append(positions, OptionAnalyticsPosition{
			ID: fmt.Sprintf("lot-%02d", index), Contract: contract, Quantity: quantity,
			EntryPremium: 5, EntryAt: start,
		})
	}
	for snapshotIndex := 0; snapshotIndex < 8; snapshotIndex++ {
		asOf := start.Add(time.Duration(snapshotIndex*7) * 24 * time.Hour)
		spot := 98 + float64(snapshotIndex%5)
		snapshot := OptionChainSnapshot{AsOf: asOf, UnderlyingSpot: spot, Rate: 0.03, DividendYield: 0.01}
		for _, position := range positions {
			years := expiration.Sub(asOf).Hours() / (24 * 365)
			model, err := pricing.Calculate(pricing.Inputs{
				Option: position.Contract.Type, Spot: spot, Strike: position.Contract.Strike,
				Years: years, Rate: snapshot.Rate, DividendYield: snapshot.DividendYield, Volatility: 0.25,
			})
			if err != nil {
				panic(err)
			}
			midpoint := model.Price
			snapshot.Quotes = append(snapshot.Quotes, OptionAnalyticsQuote{
				Contract: position.Contract,
				Bid:      math.Max(0, midpoint-0.01),
				Ask:      midpoint + 0.01,
			})
		}
		snapshots = append(snapshots, snapshot)
	}
	return OptionAnalyticsInput{InitialEquity: 10_000, Positions: positions, Snapshots: snapshots}
}

func BenchmarkAnalyzeOptionPositions(b *testing.B) {
	input := optionAnalyticsBenchmarkInput()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		result, err := AnalyzeOptionPositions(input)
		if err != nil {
			b.Fatal(err)
		}
		optionAnalyticsBenchmarkResult = result
	}
}
