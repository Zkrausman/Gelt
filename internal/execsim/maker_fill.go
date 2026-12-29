package execsim

import (
	"errors"
	"strings"

	"gelt/internal/money"
)

// These are synthetic one-way assumptions from FLEET-657. BTC and ETH
// are alternatives for the same sleeve, never two allocations.
const (
	MakerSleeveUSD = 225
	ETFFeeBPS      = 5
	CryptoMakerBPS = 15
	CryptoTakerBPS = 25
)

// MakerScenario uses a full spread and incremental drift beyond the
// opposite touch. AdverseSelection is the conditional mean on fills.
// TimeoutRatio is the expected fraction executed passively by timeout.
type MakerScenario struct {
	Spread, AdverseSelection, MissedChase, TimeoutChase money.Decimal
	FillProbability, TimeoutRatio                       money.Decimal
}

type MakerCost struct {
	BPS, USD money.Decimal
}

// MakerThreshold is the equality point. Retain both terms so even a
// recurring probability can be reconstructed exactly from the report.
type MakerThreshold struct {
	Numerator, Denominator, Probability money.Decimal
}

type MakerComparison struct {
	Asset                                string
	Stress                               int
	MakerFee, TakerFee                   money.Decimal
	TakerCollar, MakerRest, TimeoutCross MakerCost
	Breakeven                            *MakerThreshold
	RestBeatsTaker                       bool
}

func makerInput(v, limit money.Decimal) bool {
	if !v.Valid() || v.Sign() < 0 || v.Cmp(limit) > 0 {
		return false
	}
	s := v.String()
	_, places, _ := strings.Cut(s, ".")
	return !strings.Contains(s, "/") && len(places) <= 6
}

func (s MakerScenario) valid() bool {
	for _, v := range []money.Decimal{s.Spread, s.AdverseSelection, s.MissedChase, s.TimeoutChase} {
		if !makerInput(v, scale) {
			return false
		}
	}
	// Partial quantity can be available even when a full fill is impossible.
	return makerInput(s.FillProbability, unit) && makerInput(s.TimeoutRatio, unit)
}

func makerCost(bps money.Decimal) MakerCost {
	return MakerCost{BPS: bps, USD: bps.Mul(money.Int(MakerSleeveUSD)).Quo(scale)}
}

func (s MakerScenario) compare(asset string, stress int) MakerComparison {
	maker, taker := ETFFeeBPS, ETFFeeBPS
	if asset != "ETF" {
		maker, taker = CryptoMakerBPS, CryptoTakerBPS
	}
	r := MakerComparison{
		Asset: asset, Stress: stress,
		MakerFee: money.Int(int64(maker * stress)), TakerFee: money.Int(int64(taker * stress)),
	}
	half := s.Spread.Quo(money.Int(2))
	cross := r.TakerFee.Add(half)
	filled := r.MakerFee.Sub(half).Add(s.AdverseSelection)
	expected := func(passive, drift money.Decimal) MakerCost {
		rest := passive.Mul(filled)
		remainder := unit.Sub(passive).Mul(cross.Add(drift))
		return makerCost(rest.Add(remainder))
	}
	r.TakerCollar = makerCost(cross)
	r.MakerRest = expected(s.FillProbability, s.MissedChase)
	r.TimeoutCross = expected(s.TimeoutRatio, s.TimeoutChase)
	r.RestBeatsTaker = r.MakerRest.BPS.Cmp(cross) < 0

	// Crossing after a miss costs at least as much as crossing now.
	// If even a certain fill cannot improve on it, no p in [0,1] wins.
	if saving := cross.Sub(filled); saving.Sign() > 0 {
		den := saving.Add(s.MissedChase)
		r.Breakeven = &MakerThreshold{
			Numerator: s.MissedChase, Denominator: den,
			Probability: s.MissedChase.Quo(den),
		}
	}
	return r
}

// CompareMakerFill applies identical queue assumptions to isolate fee
// effects. Only fees are stressed. Each result prices one synthetic side.
func CompareMakerFill(s MakerScenario) ([]MakerComparison, error) {
	if !s.valid() {
		return nil, errors.New("invalid synthetic maker assumptions")
	}
	rows := make([]MakerComparison, 0, 9)
	for _, asset := range []string{"ETF", "BTC", "ETH"} {
		for stress := 1; stress <= 3; stress++ {
			rows = append(rows, s.compare(asset, stress))
		}
	}
	return rows, nil
}
