package risk

import (
	"errors"

	"gelt/internal/money"
)

// BreakerStressLimit bounds one synthetic snapshot before decoding.
const BreakerStressLimit = 16 << 10

var errBreakerStress = errors.New("invalid synthetic breaker stress fixture")

// BreakerStressReport describes a hypothetical single gap. A buffer above
// the breaker never grants authority or clears a previously latched halt.
type BreakerStressReport struct {
	Schema                 string `json:"schema"`
	Tier3Locked            bool   `json:"tier3_locked"`
	ReferenceUSD           string `json:"reference_usd"`
	BreakerUSD             string `json:"breaker_usd"`
	SettledCashUSD         string `json:"settled_cash_usd"`
	PendingExcludedUSD     string `json:"pending_excluded_usd"`
	PostGapETFUSD          string `json:"post_gap_etf_usd"`
	PostGapCryptoUSD       string `json:"post_gap_crypto_usd"`
	PostGapEquityUSD       string `json:"post_gap_equity_usd"`
	DistanceUSD            string `json:"distance_to_breaker_usd"`
	DistanceBPS            string `json:"distance_to_breaker_bps"`
	Breached               bool   `json:"breaker_breached"`
	PendingWouldMaskBreach bool   `json:"pending_would_mask_breach"`
	OwnerBTCFloor          string `json:"owner_btc_floor"`
	OwnerBTC               string `json:"owner_btc"`
	StrategyBTC            string `json:"strategy_btc"`
	OwnerBTCConserved      bool   `json:"owner_btc_conserved"`
}

// Each sleeve supplies exactly one signed downside shock, in bps or percent.
type downsideGap struct{ multiplier money.Decimal }

func (g *downsideGap) UnmarshalJSON(raw []byte) error {
	var shock tier3Decimal
	scale := money.Int(10000)
	if !tier3Object(raw, map[string]any{"bps": &shock}) {
		if !tier3Object(raw, map[string]any{"pct": &shock}) {
			return errBreakerStress
		}
		scale = money.Int(100)
	}
	if shock.Sign() > 0 || shock.Abs().Cmp(scale) > 0 {
		return errBreakerStress
	}
	g.multiplier = money.Int(1).Add(shock.Quo(scale))
	return nil
}

// EvaluateBreakerStress marks only settled cash and strategy sleeves.
// Pending claims and the owner's BTC never contribute to breaker equity.
func EvaluateBreakerStress(raw []byte) (BreakerStressReport, error) {
	var schema string
	var locked bool
	var cash, pending, etf, crypto, owner, total tier3Decimal
	var etfGap, cryptoGap downsideGap
	if len(raw) == 0 || len(raw) > BreakerStressLimit || !tier3Object(raw, map[string]any{
		"schema":                  &schema,
		"tier3_locked":            &locked,
		"settled_cash_usd":        &cash,
		"pending_receivables_usd": &pending,
		"etf_mark_usd":            &etf,
		"crypto_strategy_usd":     &crypto,
		"owner_btc":               &owner,
		"total_btc":               &total,
		"etf_gap":                 &etfGap,
		"crypto_gap":              &cryptoGap,
	}) || schema != "gelt.synthetic.breaker_stress.v1" || !locked ||
		cash.Sign() < 0 || pending.Sign() < 0 || etf.Sign() < 0 || crypto.Sign() < 0 {
		return BreakerStressReport{}, errBreakerStress
	}

	floor := money.MustParse("0.000207247")
	strategy := total.Sub(owner.Decimal)
	if owner.Cmp(floor) < 0 || strategy.Sign() < 0 || (strategy.IsZero() && crypto.Sign() > 0) {
		return BreakerStressReport{}, errBreakerStress
	}

	reference, breaker := money.Int(500), money.Int(425)
	postETF := etf.Mul(etfGap.multiplier)
	postCrypto := crypto.Mul(cryptoGap.multiplier)
	equity := cash.Add(postETF).Add(postCrypto)
	distance := equity.Sub(breaker)
	bps := distance.Mul(money.Int(10000)).Quo(reference)
	breached := distance.Sign() <= 0

	return BreakerStressReport{
		Schema: "gelt.synthetic.breaker_stress_report.v1", Tier3Locked: true,
		ReferenceUSD: reference.String(), BreakerUSD: breaker.String(),
		SettledCashUSD: cash.String(), PendingExcludedUSD: pending.String(),
		PostGapETFUSD: postETF.String(), PostGapCryptoUSD: postCrypto.String(),
		PostGapEquityUSD: equity.String(), DistanceUSD: distance.String(), DistanceBPS: bps.String(),
		Breached: breached, PendingWouldMaskBreach: breached && pending.Cmp(distance.Abs()) > 0,
		OwnerBTCFloor: floor.String(), OwnerBTC: owner.String(), StrategyBTC: strategy.String(),
		OwnerBTCConserved: true,
	}, nil
}
