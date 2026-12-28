package options

import (
	"slices"
	"strings"

	"gelt/internal/money"
)

// FrontierConfig describes one synthetic contract per leg. Nil ticks select
// all three scenarios. Nil PremiumPct uses the full-width loss ceiling.
type FrontierConfig struct {
	EquityUSD         money.Decimal
	FeePerContractUSD money.Decimal
	ComboSpreadsUSD   []money.Decimal
	PremiumPct        *money.Decimal
	Summaries         []FrontierSummary
}

// FrontierSummary is a caller-supplied median of matched two-leg natural
// bid-ask widths per share. CorpusStats.MedianSpreadBPS is a single-leg
// ratio and cannot be substituted for this measurement.
type FrontierSummary struct {
	Evidence, Feed, ContractTermsStatus string
	Root                                string
	WidthUSD                            money.Decimal
	Pairs                               int
	MedianNaturalComboUSD               money.Decimal
}

type FrontierComparison struct {
	FrontierSummary
	TheoreticalComboUSD money.Decimal
	MedianMinusFloorUSD money.Decimal
}

type FrontierReport struct {
	Tier3Locked                                           bool
	Route, Qualification, OptionsLiveUnlockUSD            string
	GateStatus, LossBasis, ThresholdBasis, ObservedStatus string
	EquityUSD, SleeveUSD                                  money.Decimal
	PremiumPct                                            *money.Decimal
	Scenarios                                             []FrontierScenario
	Comparisons                                           []FrontierComparison
}

// Minima refer to the report's ThresholdBasis. With no premium these
// describe only the gross-width bound, never an established clearance.
type FrontierScenario struct {
	Kind                                   string
	ComboSpreadUSD                         money.Decimal
	FeeMultiplier                          int
	FeePerContractUSD, FeesUSD             money.Decimal
	OneSpreadBPSOfSleeve, RoundTripDragUSD money.Decimal
	MinWidthUSD, MinEquityAtGateUSD        money.Decimal
	MinTestedWidthUSD, MinTestedEquityUSD  *money.Decimal
	Widths                                 []FrontierWidth
}

// The gross bound is always available. Only an explicit premium can
// establish a modeled maximum loss, its drag ratio and a passing gate.
type FrontierWidth struct {
	WidthUSD, ReservedUSD, MinAccountUSDFor15PctCap money.Decimal
	LossCeilingUSD, DragBPSFloor                    money.Decimal
	Meets150BPSBound                                bool
	MaxLossUSD, DragBPSOfMaxLoss                    *money.Decimal
	Clears150BPSGate, Fits15PctCap                  bool
}

func frontierTicks(input []money.Decimal) ([]money.Decimal, error) {
	allowed := []money.Decimal{money.MustParse("0.02"), money.MustParse("0.04"), money.MustParse("0.05")}
	if input == nil {
		return allowed, nil
	}
	if len(input) == 0 || len(input) > len(allowed) {
		return nil, errFixture
	}
	for i, tick := range input {
		if !slices.Contains(allowed, tick) || slices.Contains(input[:i], tick) {
			return nil, errFixture
		}
	}
	ticks := slices.Clone(input)
	slices.SortFunc(ticks, money.Decimal.Cmp)
	return ticks, nil
}

func frontierAmount(v money.Decimal, places int) bool {
	if !v.Valid() || !snapshotPrice.MatchString(v.String()) {
		return false
	}
	_, fraction, _ := strings.Cut(v.String(), ".")
	return len(fraction) <= places
}

// EvaluateWidthFrontier stresses the full two-leg spread on each side,
// consistent with FLEET-783. No symbol, premium or fill is inferred.
func EvaluateWidthFrontier(cfg FrontierConfig) (FrontierReport, error) {
	ticks, err := frontierTicks(cfg.ComboSpreadsUSD)
	if err != nil || !frontierAmount(cfg.EquityUSD, 2) || cfg.EquityUSD.Sign() <= 0 ||
		!frontierAmount(cfg.FeePerContractUSD, 16) || cfg.FeePerContractUSD.Sign() < 0 {
		return FrontierReport{}, errFixture
	}
	r := FrontierReport{
		Tier3Locked: true, Route: "ROUTE_SHADOW_ONLY", Qualification: "NOT_QUALIFIED", OptionsLiveUnlockUSD: "2500.00",
		GateStatus: viabilityLocked, LossBasis: "GROSS_WIDTH_CEILING", ThresholdBasis: "BOUND_ONLY", ObservedStatus: "UNAVAILABLE",
		EquityUSD: cfg.EquityUSD, SleeveUSD: cfg.EquityUSD.Mul(money.MustParse("0.15")),
	}
	if cfg.EquityUSD.Cmp(money.Int(2500)) >= 0 {
		r.GateStatus = "TIER3_LOCKED"
	}
	if cfg.PremiumPct != nil {
		p := *cfg.PremiumPct
		if !frontierAmount(p, 2) || p.Sign() <= 0 || p.Cmp(money.Int(100)) >= 0 {
			return FrontierReport{}, errFixture
		}
		r.LossBasis, r.PremiumPct = "SYNTHETIC_PREMIUM_PCT", &p
		r.ThresholdBasis = "SYNTHETIC_PREMIUM"
	}
	if err := r.compareSummaries(cfg.Summaries, ticks); err != nil {
		return FrontierReport{}, err
	}
	for _, tick := range ticks {
		for multiplier := 1; multiplier <= 2; multiplier++ {
			fee := cfg.FeePerContractUSD.Mul(money.Int(int64(multiplier)))
			for _, kind := range []string{"debit", "credit"} {
				r.Scenarios = append(r.Scenarios, r.scenario(kind, tick, multiplier, fee))
			}
		}
	}
	return r, nil
}

func (r FrontierReport) scenario(kind string, tick money.Decimal, multiplier int, fee money.Decimal) FrontierScenario {
	hundred := money.Int(100)
	bps := money.Int(10000)
	sleeve := money.MustParse("0.15")
	oneSpread := tick.Mul(hundred)
	fees := fee.Mul(money.Int(4))
	drag := oneSpread.Mul(money.Int(2)).Add(fees)

	// Per $1 of strike width, $100 of gross exposure. A supplied percent
	// is numerically the premium in dollars for that $1-wide contract.
	lossPerDollar, reservePerDollar := hundred, hundred
	if r.PremiumPct != nil {
		if kind == "debit" {
			lossPerDollar, reservePerDollar = *r.PremiumPct, *r.PremiumPct
		} else {
			lossPerDollar = hundred.Sub(*r.PremiumPct)
		}
	}
	// Use pre-cost loss as denominator. Raising fees can never dilute
	// measured drag. Reserve all four fees and never net credit against cash.
	minWidth := drag.Mul(bps).Quo(money.Int(verticalDragLimit).Mul(lossPerDollar))
	reserve := func(width money.Decimal) money.Decimal {
		return width.Mul(reservePerDollar).Add(fees)
	}
	s := FrontierScenario{
		Kind: kind, ComboSpreadUSD: tick, FeeMultiplier: multiplier, FeePerContractUSD: fee, FeesUSD: fees,
		OneSpreadBPSOfSleeve: oneSpread.Mul(bps).Quo(r.SleeveUSD), RoundTripDragUSD: drag,
		MinWidthUSD: minWidth, MinEquityAtGateUSD: reserve(minWidth).Quo(sleeve),
	}
	for _, n := range []int64{1, 2, 3, 5} {
		width := money.Int(n)
		ceiling := width.Mul(hundred)
		required := reserve(width)
		row := FrontierWidth{
			WidthUSD: width, ReservedUSD: required, MinAccountUSDFor15PctCap: required.Quo(sleeve),
			LossCeilingUSD: ceiling, DragBPSFloor: drag.Mul(bps).Quo(ceiling),
			Meets150BPSBound: withinDrag(drag, ceiling), Fits15PctCap: required.Cmp(r.SleeveUSD) <= 0,
		}
		if r.PremiumPct != nil {
			loss := width.Mul(lossPerDollar)
			ratio := drag.Mul(bps).Quo(loss)
			row.MaxLossUSD, row.DragBPSOfMaxLoss = &loss, &ratio
			row.Clears150BPSGate = withinDrag(drag, loss)
		}
		if width.Cmp(minWidth) >= 0 && s.MinTestedWidthUSD == nil {
			s.MinTestedWidthUSD, s.MinTestedEquityUSD = &row.WidthUSD, &row.MinAccountUSDFor15PctCap
		}
		s.Widths = append(s.Widths, row)
	}
	return s
}

func (r *FrontierReport) compareSummaries(rows []FrontierSummary, ticks []money.Decimal) error {
	if rows == nil {
		return nil
	}
	if len(rows) == 0 || len(rows) > 12 {
		return errFixture
	}
	seen := make(map[string]bool)
	for _, v := range rows {
		if (v.Evidence != "RECORDED_INDICATIVE" && v.Evidence != "SYNTHETIC") || v.Evidence != rows[0].Evidence ||
			v.Feed != "indicative" || v.ContractTermsStatus != "VERIFIED_STANDARD_CONTRACTS" ||
			(v.Root != "SPY" && v.Root != "QQQ" && v.Root != "IBIT") || v.Pairs <= 0 ||
			!slices.Contains([]money.Decimal{money.Int(1), money.Int(2), money.Int(3), money.Int(5)}, v.WidthUSD) ||
			!frontierAmount(v.MedianNaturalComboUSD, 16) || v.MedianNaturalComboUSD.Sign() <= 0 {
			return errFixture
		}
		key := v.Root + v.WidthUSD.String()
		if seen[key] {
			return errFixture
		}
		seen[key] = true
		if v.Evidence == "RECORDED_INDICATIVE" {
			r.ObservedStatus = "SUPPLIED_SUMMARY_ONLY"
		}
		for _, tick := range ticks {
			r.Comparisons = append(r.Comparisons, FrontierComparison{v, tick, v.MedianNaturalComboUSD.Sub(tick)})
		}
	}
	return nil
}
