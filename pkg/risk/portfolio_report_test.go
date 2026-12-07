package risk

import (
	"errors"
	"math"
	"reflect"
	"strconv"
	"sync"
	"testing"

	"gelt/pkg/pricing"
)

func riskReportFloat(value float64) *float64 { return &value }

func completeRiskPosition(id string, quantity int64, optionType pricing.OptionType, mark, spot, delta, gamma, theta, vega float64) PortfolioRiskPosition {
	return PortfolioRiskPosition{
		ID: id, Underlying: "XYZ", OptionType: optionType, Quantity: quantity, Multiplier: 100,
		OptionMarkUSD: riskReportFloat(mark), UnderlyingSpotUSD: riskReportFloat(spot),
		Delta: riskReportFloat(delta), Gamma: riskReportFloat(gamma),
		Theta: riskReportFloat(theta), Vega: riskReportFloat(vega),
	}
}

func TestAnalyzePortfolioRiskAggregatesSignedGreeksExposureAndLimits(t *testing.T) {
	input := PortfolioRiskInput{
		Positions: []PortfolioRiskPosition{
			completeRiskPosition("short-put", -1, pricing.Put, 5, 50, -0.4, 0.08, -0.03, 0.5),
			completeRiskPosition("long-call", 2, pricing.Call, 3, 50, 0.6, 0.1, -0.02, 0.4),
		},
		CurrentEquityUSD: riskReportFloat(900), PeakEquityUSD: riskReportFloat(1000),
		Limits: PortfolioRiskLimits{
			MaxGrossOptionMarketValueUSD:           riskReportFloat(1000),
			MaxGrossDeltaAdjustedExposureUSD:       riskReportFloat(7000),
			MaxAbsoluteNetDeltaAdjustedExposureUSD: riskReportFloat(7500),
			MaxDrawdownPct:                         riskReportFloat(10),
		},
	}
	before := append([]PortfolioRiskPosition(nil), input.Positions...)
	report, err := AnalyzePortfolioRisk(input)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(input.Positions, before) {
		t.Fatal("analysis mutated caller positions")
	}
	if report.DataBasis != "caller_supplied_unverified" || report.PositionCount != 2 {
		t.Fatalf("unexpected identity: %+v", report)
	}
	for name, gotWant := range map[string][2]float64{
		"delta":                       {160, *report.NetGreeks.Delta.Value},
		"gamma":                       {12, *report.NetGreeks.Gamma.Value},
		"theta":                       {-1, *report.NetGreeks.Theta.Value},
		"vega":                        {30, *report.NetGreeks.Vega.Value},
		"gross option value":          {1100, *report.Exposure.GrossOptionMarketValueUSD.Value},
		"net option value":            {100, *report.Exposure.NetOptionMarketValueUSD.Value},
		"gross delta exposure":        {8000, *report.Exposure.GrossDeltaAdjustedExposureUSD.Value},
		"net delta exposure":          {8000, *report.Exposure.NetDeltaAdjustedExposureUSD.Value},
		"absolute net delta exposure": {8000, *report.Exposure.AbsoluteNetDeltaAdjustedExposureUSD.Value},
		"drawdown":                    {10, *report.DrawdownPct.Value},
	} {
		if gotWant[0] != gotWant[1] {
			t.Errorf("%s = %g, want %g", name, gotWant[1], gotWant[0])
		}
	}
	for _, metric := range []PortfolioRiskMetric{
		report.NetGreeks.Delta, report.NetGreeks.Gamma, report.NetGreeks.Theta, report.NetGreeks.Vega,
		report.Exposure.GrossOptionMarketValueUSD, report.Exposure.NetOptionMarketValueUSD,
		report.Exposure.GrossDeltaAdjustedExposureUSD, report.Exposure.NetDeltaAdjustedExposureUSD,
		report.Exposure.AbsoluteNetDeltaAdjustedExposureUSD,
	} {
		if metric.Coverage.RequiredCount != 2 || metric.Coverage.AvailableCount != 2 || len(metric.Coverage.MissingItems) != 0 {
			t.Errorf("unexpected complete metric coverage: %+v", metric.Coverage)
		}
	}
	wantStatuses := []PortfolioRiskLimitStatus{
		PortfolioRiskLimitExceeded, PortfolioRiskLimitExceeded,
		PortfolioRiskLimitExceeded, PortfolioRiskLimitWithin,
	}
	if len(report.LimitEvaluations) != len(wantStatuses) {
		t.Fatalf("got %d limit evaluations", len(report.LimitEvaluations))
	}
	for i, want := range wantStatuses {
		if got := report.LimitEvaluations[i].Status; got != want {
			t.Errorf("limit %q status=%q want %q", report.LimitEvaluations[i].Metric, got, want)
		}
	}
}

func TestAnalyzePortfolioRiskMissingCoverageIsMetricSpecificAndSorted(t *testing.T) {
	a := completeRiskPosition("a", 1, pricing.Call, 2, 10, 0.5, 0.1, -0.2, 0.3)
	z := completeRiskPosition("z", -1, pricing.Put, 4, 20, -0.4, 0.2, -0.1, 0.4)
	a.OptionMarkUSD, z.OptionMarkUSD = nil, nil
	a.Delta, a.Gamma, a.Vega = nil, nil, nil
	z.Delta, z.UnderlyingSpotUSD, z.Gamma, z.Vega = nil, nil, nil, nil
	input := PortfolioRiskInput{
		Positions: []PortfolioRiskPosition{z, a}, PeakEquityUSD: riskReportFloat(100),
		Limits: PortfolioRiskLimits{MaxGrossOptionMarketValueUSD: riskReportFloat(0), MaxDrawdownPct: riskReportFloat(5)},
	}
	report, err := AnalyzePortfolioRisk(input)
	if err != nil {
		t.Fatal(err)
	}
	for name, metric := range map[string]PortfolioRiskMetric{
		"delta":                       report.NetGreeks.Delta,
		"gamma":                       report.NetGreeks.Gamma,
		"vega":                        report.NetGreeks.Vega,
		"gross mark":                  report.Exposure.GrossOptionMarketValueUSD,
		"net mark":                    report.Exposure.NetOptionMarketValueUSD,
		"gross delta exposure":        report.Exposure.GrossDeltaAdjustedExposureUSD,
		"net delta exposure":          report.Exposure.NetDeltaAdjustedExposureUSD,
		"absolute net delta exposure": report.Exposure.AbsoluteNetDeltaAdjustedExposureUSD,
		"drawdown":                    report.DrawdownPct,
	} {
		if metric.Value != nil {
			t.Errorf("%s should be unavailable, got %g", name, *metric.Value)
		}
	}
	if got := report.NetGreeks.Theta; got.Value == nil || *got.Value != -10 || got.Coverage.AvailableCount != 2 {
		t.Errorf("complete theta should retain supplied signed values: %+v", got)
	}
	for _, metric := range []PortfolioRiskMetric{report.Exposure.GrossOptionMarketValueUSD, report.Exposure.GrossDeltaAdjustedExposureUSD, report.NetGreeks.Delta, report.NetGreeks.Gamma, report.NetGreeks.Vega} {
		if !reflect.DeepEqual(metric.Coverage.MissingItems, []string{"a", "z"}) {
			t.Errorf("missing IDs not sorted: %+v", metric.Coverage)
		}
	}
	if !reflect.DeepEqual(report.DrawdownPct.Coverage.MissingItems, []string{"current_equity_usd"}) {
		t.Errorf("unexpected drawdown coverage: %+v", report.DrawdownPct.Coverage)
	}
	if report.LimitEvaluations[0].Status != PortfolioRiskLimitUnavailable || report.LimitEvaluations[0].Limit == nil || *report.LimitEvaluations[0].Limit != 0 {
		t.Errorf("configured exposure limit did not preserve unavailable data: %+v", report.LimitEvaluations[0])
	}
	if report.LimitEvaluations[1].Status != PortfolioRiskLimitNotConfigured || report.LimitEvaluations[1].Limit != nil {
		t.Errorf("unconfigured limit became configured: %+v", report.LimitEvaluations[1])
	}
	if report.LimitEvaluations[3].Status != PortfolioRiskLimitUnavailable {
		t.Errorf("configured drawdown limit did not preserve unavailable data: %+v", report.LimitEvaluations[3])
	}
}

func TestAnalyzePortfolioRiskEmptySnapshotIsCompleteZero(t *testing.T) {
	report, err := AnalyzePortfolioRisk(PortfolioRiskInput{
		Positions: []PortfolioRiskPosition{},
		Limits:    PortfolioRiskLimits{MaxGrossOptionMarketValueUSD: riskReportFloat(0)},
	})
	if err != nil {
		t.Fatal(err)
	}
	metrics := []PortfolioRiskMetric{
		report.NetGreeks.Delta, report.NetGreeks.Gamma, report.NetGreeks.Theta, report.NetGreeks.Vega,
		report.Exposure.GrossOptionMarketValueUSD, report.Exposure.NetOptionMarketValueUSD,
		report.Exposure.GrossDeltaAdjustedExposureUSD, report.Exposure.NetDeltaAdjustedExposureUSD,
		report.Exposure.AbsoluteNetDeltaAdjustedExposureUSD,
	}
	for _, metric := range metrics {
		if metric.Value == nil || *metric.Value != 0 || metric.Coverage.RequiredCount != 0 || metric.Coverage.AvailableCount != 0 || metric.Coverage.MissingItems == nil {
			t.Errorf("empty aggregate is not an explicit zero: %+v", metric)
		}
	}
	if report.DrawdownPct.Value != nil || !reflect.DeepEqual(report.DrawdownPct.Coverage.MissingItems, []string{"current_equity_usd", "peak_equity_usd"}) {
		t.Errorf("empty supplied equity should be unavailable: %+v", report.DrawdownPct)
	}
	if report.LimitEvaluations[0].Status != PortfolioRiskLimitWithin || report.LimitEvaluations[0].Limit == nil || *report.LimitEvaluations[0].Limit != 0 {
		t.Errorf("configured zero threshold was not honored: %+v", report.LimitEvaluations[0])
	}
	for _, evaluation := range report.LimitEvaluations[1:] {
		if evaluation.Status != PortfolioRiskLimitNotConfigured {
			t.Errorf("unexpected unconfigured limit status: %+v", evaluation)
		}
	}
}

func TestAnalyzePortfolioRiskNetExposureRetainsResidualAfterCancellation(t *testing.T) {
	largeLong := completeRiskPosition("a-large-long", maxPortfolioRiskQuantity, pricing.Call, 0, maxPortfolioRiskInputValue, maxPortfolioRiskInputValue, 0, 0, 0)
	largeLong.Multiplier = maxPortfolioRiskMultiplier
	largeShort := completeRiskPosition("c-large-short", -maxPortfolioRiskQuantity, pricing.Put, 0, maxPortfolioRiskInputValue, maxPortfolioRiskInputValue, 0, 0, 0)
	largeShort.Multiplier = maxPortfolioRiskMultiplier
	smallLong := completeRiskPosition("b-small-long", 1, pricing.Call, 0, maxPortfolioRiskInputValue, 1e-6, 0, 0, 0)
	smallLong.Multiplier = 1
	input := PortfolioRiskInput{
		Positions: []PortfolioRiskPosition{largeLong, smallLong, largeShort},
		Limits:    PortfolioRiskLimits{MaxAbsoluteNetDeltaAdjustedExposureUSD: riskReportFloat(0)},
	}

	report, err := AnalyzePortfolioRisk(input)
	if err != nil {
		t.Fatal(err)
	}
	if got := *report.Exposure.NetDeltaAdjustedExposureUSD.Value; got != 1 {
		t.Fatalf("net delta-adjusted exposure = %.17g, want retained residual 1 after cancellation", got)
	}
	if got := *report.Exposure.AbsoluteNetDeltaAdjustedExposureUSD.Value; got != 1 {
		t.Fatalf("absolute net delta-adjusted exposure = %.17g, want 1", got)
	}
	if got := report.LimitEvaluations[2].Status; got != PortfolioRiskLimitExceeded {
		t.Fatalf("zero absolute-net limit status = %q, want exceeded", got)
	}
}

func TestAnalyzePortfolioRiskRejectsInvalidAndAmbiguousDomains(t *testing.T) {
	valid := completeRiskPosition("valid", 1, pricing.Call, 1, 10, 0.5, 0.1, -0.1, 0.2)
	for _, tc := range []struct {
		name  string
		input PortfolioRiskInput
	}{
		{"omitted positions", PortfolioRiskInput{}},
		{"null positions", PortfolioRiskInput{Positions: nil}},
		{"duplicate ID", PortfolioRiskInput{Positions: []PortfolioRiskPosition{valid, valid}}},
		{"invalid option", PortfolioRiskInput{Positions: []PortfolioRiskPosition{func() PortfolioRiskPosition { p := valid; p.OptionType = "stock"; return p }()}}},
		{"invalid UTF-8 ID", PortfolioRiskInput{Positions: []PortfolioRiskPosition{func() PortfolioRiskPosition { p := valid; p.ID = string([]byte{'x', 0xff}); return p }()}}},
		{"blank underlying", PortfolioRiskInput{Positions: []PortfolioRiskPosition{func() PortfolioRiskPosition { p := valid; p.Underlying = " X "; return p }()}}},
		{"zero quantity", PortfolioRiskInput{Positions: []PortfolioRiskPosition{func() PortfolioRiskPosition { p := valid; p.Quantity = 0; return p }()}}},
		{"invalid multiplier", PortfolioRiskInput{Positions: []PortfolioRiskPosition{func() PortfolioRiskPosition { p := valid; p.Multiplier = 0; return p }()}}},
		{"negative mark", PortfolioRiskInput{Positions: []PortfolioRiskPosition{func() PortfolioRiskPosition { p := valid; p.OptionMarkUSD = riskReportFloat(-1); return p }()}}},
		{"nonpositive spot", PortfolioRiskInput{Positions: []PortfolioRiskPosition{func() PortfolioRiskPosition { p := valid; p.UnderlyingSpotUSD = riskReportFloat(0); return p }()}}},
		{"nonfinite greek", PortfolioRiskInput{Positions: []PortfolioRiskPosition{func() PortfolioRiskPosition { p := valid; p.Delta = riskReportFloat(math.NaN()); return p }()}}},
		{"excessive quantity", PortfolioRiskInput{Positions: []PortfolioRiskPosition{func() PortfolioRiskPosition { p := valid; p.Quantity = maxPortfolioRiskQuantity + 1; return p }()}}},
		{"current above peak", PortfolioRiskInput{Positions: []PortfolioRiskPosition{}, CurrentEquityUSD: riskReportFloat(101), PeakEquityUSD: riskReportFloat(100)}},
		{"nonpositive peak", PortfolioRiskInput{Positions: []PortfolioRiskPosition{}, PeakEquityUSD: riskReportFloat(0)}},
		{"negative limit", PortfolioRiskInput{Positions: []PortfolioRiskPosition{}, Limits: PortfolioRiskLimits{MaxDrawdownPct: riskReportFloat(-1)}}},
		{"nonfinite limit", PortfolioRiskInput{Positions: []PortfolioRiskPosition{}, Limits: PortfolioRiskLimits{MaxGrossOptionMarketValueUSD: riskReportFloat(math.Inf(1))}}},
		{"drawdown overflow", PortfolioRiskInput{Positions: []PortfolioRiskPosition{}, CurrentEquityUSD: riskReportFloat(-maxPortfolioRiskEquity), PeakEquityUSD: riskReportFloat(math.SmallestNonzeroFloat64)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := AnalyzePortfolioRisk(tc.input)
			if !errors.Is(err, ErrInvalidPortfolioRiskInput) {
				t.Fatalf("expected typed input error, got %v", err)
			}
		})
	}
	tooMany := make([]PortfolioRiskPosition, maxPortfolioRiskPositions+1)
	for i := range tooMany {
		tooMany[i] = completeRiskPosition("id", 1, pricing.Call, 1, 10, 0.5, 0.1, -0.1, 0.2)
		tooMany[i].ID = "id-" + strconv.Itoa(i)
	}
	if _, err := AnalyzePortfolioRisk(PortfolioRiskInput{Positions: tooMany}); !errors.Is(err, ErrInvalidPortfolioRiskInput) {
		t.Fatalf("expected position cap error, got %v", err)
	}
	boundary := completeRiskPosition("boundary", maxPortfolioRiskQuantity, pricing.Call, maxPortfolioRiskInputValue, maxPortfolioRiskInputValue, maxPortfolioRiskInputValue, maxPortfolioRiskInputValue, -maxPortfolioRiskInputValue, maxPortfolioRiskInputValue)
	boundary.Multiplier = maxPortfolioRiskMultiplier
	if _, err := AnalyzePortfolioRisk(PortfolioRiskInput{Positions: []PortfolioRiskPosition{boundary}}); err != nil {
		t.Fatalf("documented numeric maximums were rejected: %v", err)
	}
}

func TestAnalyzePortfolioRiskIsPermutationStableAndConcurrentReadOnly(t *testing.T) {
	input := PortfolioRiskInput{Positions: []PortfolioRiskPosition{
		completeRiskPosition("c", 3, pricing.Call, 1, 30, 0.3, 0.03, -0.3, 0.3),
		completeRiskPosition("a", -2, pricing.Put, 2, 20, -0.2, 0.02, -0.2, 0.2),
		completeRiskPosition("b", 4, pricing.Call, 3, 10, 0.1, 0.01, -0.1, 0.1),
	}}
	reversed := append([]PortfolioRiskPosition(nil), input.Positions...)
	reversed[0], reversed[2] = reversed[2], reversed[0]
	first, err := AnalyzePortfolioRisk(input)
	if err != nil {
		t.Fatal(err)
	}
	second, err := AnalyzePortfolioRisk(PortfolioRiskInput{Positions: reversed})
	if err != nil || !reflect.DeepEqual(first, second) {
		t.Fatalf("permutation changed result: err=%v", err)
	}
	want := first
	var wg sync.WaitGroup
	errCh := make(chan error, 32)
	for i := 0; i < cap(errCh); i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, err := AnalyzePortfolioRisk(input)
			if err != nil {
				errCh <- err
				return
			}
			if !reflect.DeepEqual(got, want) {
				errCh <- errors.New("concurrent result differed")
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Error(err)
	}
}
