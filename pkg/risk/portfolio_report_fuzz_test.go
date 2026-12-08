package risk

import (
	"math"
	"reflect"
	"strconv"
	"testing"

	"gelt/pkg/pricing"
)

func FuzzPortfolioRiskDescriptiveLimits(f *testing.F) {
	f.Add(uint32(0), float64(0.2), float64(0.6), uint8(0))
	f.Add(uint32(0x00a55a), float64(1.3), float64(2.7), uint8(3))
	f.Add(^uint32(0), float64(-5), float64(100), uint8(1))
	f.Fuzz(func(t *testing.T, missingMask uint32, valueRaw, limitRaw float64, countRaw uint8) {
		count := int(countRaw%4) + 1
		positions := make([]PortfolioRiskPosition, count)
		missing := make([][6]bool, count)
		for i := range positions {
			prefix := i * 6
			for field := range missing[i] {
				missing[i][field] = missingMask&(uint32(1)<<uint(prefix+field)) != 0
			}
			unit := riskFuzzUnit(valueRaw + float64(i)*0.173)
			quantity := int64(i/2 + 1)
			if i%2 == 1 {
				quantity = -quantity
			}
			position := PortfolioRiskPosition{
				ID: "p" + strconv.Itoa(i), Underlying: "SYNTH", OptionType: pricing.Call,
				Quantity: quantity, Multiplier: 100,
				OptionMarkUSD: riskReportFloat(unit * 100), UnderlyingSpotUSD: riskReportFloat(10 + unit*990),
				Delta: riskReportFloat(2*unit - 1), Gamma: riskReportFloat(unit),
				Theta: riskReportFloat(1 - 2*unit), Vega: riskReportFloat(unit * 2),
			}
			optional := []*float64{position.OptionMarkUSD, position.UnderlyingSpotUSD, position.Delta, position.Gamma, position.Theta, position.Vega}
			for field, absent := range missing[i] {
				if absent {
					optional[field] = nil
				}
			}
			position.OptionMarkUSD, position.UnderlyingSpotUSD = optional[0], optional[1]
			position.Delta, position.Gamma, position.Theta, position.Vega = optional[2], optional[3], optional[4], optional[5]
			positions[i] = position
		}

		limitUnit := riskFuzzUnit(limitRaw)
		limits := PortfolioRiskLimits{
			MaxGrossOptionMarketValueUSD:           riskReportFloat(limitUnit * 1_000_000),
			MaxGrossDeltaAdjustedExposureUSD:       riskReportFloat(limitUnit * 1_000_000_000),
			MaxAbsoluteNetDeltaAdjustedExposureUSD: riskReportFloat(riskFuzzUnit(limitRaw+0.37) * 1_000_000_000),
			MaxDrawdownPct:                         riskReportFloat(riskFuzzUnit(limitRaw+0.71) * 100),
		}
		peakEquity := 1_000.0
		drawdownPct := riskFuzzUnit(valueRaw) * 90
		currentEquity := peakEquity * (1 - drawdownPct/100)
		report, err := AnalyzePortfolioRisk(PortfolioRiskInput{
			Positions: positions, CurrentEquityUSD: riskReportFloat(currentEquity), PeakEquityUSD: riskReportFloat(peakEquity), Limits: limits,
		})
		if err != nil {
			t.Fatalf("bounded supplied inputs rejected: %v", err)
		}
		if report.DataBasis != "caller_supplied_unverified" || report.PositionCount != count || len(report.LimitEvaluations) != 4 {
			t.Fatalf("report lost its read-only provenance or shape: %+v", report)
		}

		checkCoverage := func(name string, metric PortfolioRiskMetric, fields ...int) {
			t.Helper()
			wantMissing := make([]string, 0, count)
			for i := range positions {
				isMissing := false
				for _, field := range fields {
					if missing[i][field] {
						isMissing = true
						break
					}
				}
				if isMissing {
					wantMissing = append(wantMissing, positions[i].ID)
				}
			}
			if metric.Coverage.RequiredCount != count || metric.Coverage.AvailableCount != count-len(wantMissing) || !reflect.DeepEqual(metric.Coverage.MissingItems, wantMissing) {
				t.Fatalf("%s coverage = %+v, want missing %v of %d", name, metric.Coverage, wantMissing, count)
			}
			if len(wantMissing) > 0 && metric.Value != nil {
				t.Fatalf("%s with missing inputs reported a value %g", name, *metric.Value)
			}
			if len(wantMissing) == 0 && (metric.Value == nil || math.IsNaN(*metric.Value) || math.IsInf(*metric.Value, 0)) {
				t.Fatalf("%s with complete inputs lacks a finite value: %+v", name, metric)
			}
		}
		checkCoverage("net delta", report.NetGreeks.Delta, 2)
		checkCoverage("gamma", report.NetGreeks.Gamma, 3)
		checkCoverage("theta", report.NetGreeks.Theta, 4)
		checkCoverage("vega", report.NetGreeks.Vega, 5)
		checkCoverage("gross option value", report.Exposure.GrossOptionMarketValueUSD, 0)
		checkCoverage("net option value", report.Exposure.NetOptionMarketValueUSD, 0)
		checkCoverage("gross delta exposure", report.Exposure.GrossDeltaAdjustedExposureUSD, 1, 2)
		checkCoverage("net delta exposure", report.Exposure.NetDeltaAdjustedExposureUSD, 1, 2)
		checkCoverage("absolute net delta exposure", report.Exposure.AbsoluteNetDeltaAdjustedExposureUSD, 1, 2)
		if report.DrawdownPct.Value == nil || math.Abs(*report.DrawdownPct.Value-drawdownPct) > 1e-10 || report.DrawdownPct.Coverage.RequiredCount != 2 || report.DrawdownPct.Coverage.AvailableCount != 2 || len(report.DrawdownPct.Coverage.MissingItems) != 0 {
			t.Fatalf("supplied equity drawdown should be complete at %.12g percent: %+v", drawdownPct, report.DrawdownPct)
		}

		if gross, net := report.Exposure.GrossOptionMarketValueUSD.Value, report.Exposure.NetOptionMarketValueUSD.Value; gross != nil && net != nil && *gross+1e-9 < math.Abs(*net) {
			t.Fatalf("gross option market value %g is below absolute net value %g", *gross, *net)
		}
		if gross, net := report.Exposure.GrossDeltaAdjustedExposureUSD.Value, report.Exposure.NetDeltaAdjustedExposureUSD.Value; gross != nil && net != nil && *gross+1e-9 < math.Abs(*net) {
			t.Fatalf("gross delta exposure %g is below absolute net exposure %g", *gross, *net)
		}
		if absolute, net := report.Exposure.AbsoluteNetDeltaAdjustedExposureUSD.Value, report.Exposure.NetDeltaAdjustedExposureUSD.Value; absolute != nil && net != nil && *absolute != math.Abs(*net) {
			t.Fatalf("absolute net delta exposure %g differs from |net| %g", *absolute, math.Abs(*net))
		}

		metrics := []*PortfolioRiskMetric{
			&report.Exposure.GrossOptionMarketValueUSD,
			&report.Exposure.GrossDeltaAdjustedExposureUSD,
			&report.Exposure.AbsoluteNetDeltaAdjustedExposureUSD,
			&report.DrawdownPct,
		}
		for i, evaluation := range report.LimitEvaluations {
			metric := metrics[i]
			if evaluation.Limit == nil {
				t.Fatalf("limit evaluation %d lost its configured threshold: %+v", i, evaluation)
			}
			if metric.Value == nil {
				if evaluation.Value != nil || evaluation.Status != PortfolioRiskLimitUnavailable {
					t.Fatalf("limit evaluation %q did not fail closed on missing data: %+v", evaluation.Metric, evaluation)
				}
				continue
			}
			if evaluation.Value == nil || *evaluation.Value != *metric.Value {
				t.Fatalf("limit evaluation %d does not preserve configured metric data: %+v", i, evaluation)
			}
			wantStatus := PortfolioRiskLimitWithin
			if *metric.Value > *evaluation.Limit {
				wantStatus = PortfolioRiskLimitExceeded
			}
			if evaluation.Status != wantStatus {
				t.Fatalf("limit evaluation %q status=%q want %q for value=%g limit=%g", evaluation.Metric, evaluation.Status, wantStatus, *metric.Value, *evaluation.Limit)
			}
		}
	})
}

func riskFuzzUnit(value float64) float64 {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return 0.5
	}
	unit := math.Mod(math.Abs(value), 1)
	if math.IsNaN(unit) || math.IsInf(unit, 0) {
		return 0.5
	}
	return unit
}
