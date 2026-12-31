package risk

import (
	"errors"

	"gelt/internal/money"
)

// VenueFeeReport is a comparison of synthetic terms. Even a PASS leaves
// Tier 3 locked and carries no routing, funding or promotion authority.
type VenueFeeReport struct {
	Status      string          `json:"status"`
	Tier3Locked bool            `json:"tier3_locked"`
	Reasons     []string        `json:"reasons,omitempty"`
	Crypto      *VenueExitCheck `json:"crypto,omitempty"`
	ETF         *VenueExitCheck `json:"etf,omitempty"`
}

// VenueExitCheck prices the same sellable residual on both venues.
type VenueExitCheck struct {
	ExitUSD   string         `json:"exit_usd"`
	Current   VenueExitTerms `json:"current"`
	Candidate VenueExitTerms `json:"candidate"`
}

// VenueExitTerms shows unrounded costs and the constraints on the sale.
type VenueExitTerms struct {
	DragBPS        string `json:"drag_bps"`
	DragUSD        string `json:"drag_usd"`
	MinimumUSD     string `json:"min_order_usd"`
	SettlementDays uint32 `json:"settlement_days"`
}

var errVenueEvidence = errors.New("invalid synthetic venue evidence")

type venueProfile struct {
	locked                  bool
	floor, breaker, reserve tier3Decimal
	crypto, etf             venueTerms
}

type venueTerms struct {
	fee, spread, minimum tier3Decimal
	days                 uint32
}

// EvaluateVenueFeeRegression compares two profiles without consulting a
// venue, account, lifecycle policy or wall clock. Only a complete checklist
// can pass. Keep failures in a stable order and never echo malformed input.
func EvaluateVenueFeeRegression(raw []byte) VenueFeeReport {
	report := VenueFeeReport{Status: "HOLD", Tier3Locked: true}
	var schema string
	var cryptoExit, etfExit tier3Decimal
	var current, candidate venueProfile
	if len(raw) == 0 || len(raw) > Tier3FixtureLimit || !tier3Object(raw, map[string]any{
		"schema":          &schema,
		"crypto_exit_usd": &cryptoExit,
		"etf_exit_usd":    &etfExit,
		"current":         &current,
		"candidate":       &candidate,
	}) || schema != "gelt.synthetic.venue_fee_regression.v1" ||
		!validVenueExit(cryptoExit.Decimal) || !validVenueExit(etfExit.Decimal) {
		report.Reasons = []string{"invalid_evidence"}
		return report
	}
	if !current.locksIntact() {
		report.Reasons = append(report.Reasons, "current_lock_mismatch")
	}
	if !candidate.locksIntact() {
		report.Reasons = append(report.Reasons, "candidate_lock_mismatch")
	}
	// Always include the small500 boundary orders, even when both supplied
	// exits are large. A full-sleeve liquidation can mask stranded dust.
	report.Crypto = report.checkExit("crypto", cryptoExit.Decimal, money.Int(10), current.crypto, candidate.crypto)
	report.ETF = report.checkExit("etf", etfExit.Decimal, money.Int(1), current.etf, candidate.etf)
	if len(report.Reasons) == 0 {
		report.Status = "PASS"
	}
	return report
}

func validVenueExit(exit money.Decimal) bool {
	// Each sleeve has ($500 - $50) / 2. Reserved BTC and cash are never
	// included in an exit or used to lift a residual above the minimum.
	return exit.Sign() > 0 && exit.Cmp(money.Int(225)) <= 0
}

func (p venueProfile) locksIntact() bool {
	return p.locked && p.floor.Decimal == money.MustParse("0.000207247") &&
		p.breaker.Decimal == money.Int(425) && p.reserve.Decimal == money.Int(50)
}

func (r *VenueFeeReport) checkExit(sleeve string, exit, boundary money.Decimal, current, candidate venueTerms) *VenueExitCheck {
	if candidate.drag().Cmp(current.drag()) > 0 {
		r.Reasons = append(r.Reasons, sleeve+"_drag_regression")
	}
	// Preserve every ticket size previously supported, including a smaller
	// current minimum. Also require the actual residual to be sellable even
	// if the current venue already strands it.
	minimum := candidate.minimum.Decimal
	if minimum.Cmp(current.minimum.Decimal) > 0 || minimum.Cmp(boundary) > 0 || minimum.Cmp(exit) > 0 {
		r.Reasons = append(r.Reasons, sleeve+"_stranded_exit")
	}
	if candidate.days > current.days {
		r.Reasons = append(r.Reasons, sleeve+"_settlement_delay")
	}
	return &VenueExitCheck{ExitUSD: exit.String(), Current: current.price(exit), Candidate: candidate.price(exit)}
}

func (t venueTerms) drag() money.Decimal {
	// Both inputs are one-way costs on the same gross order notional.
	return t.fee.Add(t.spread.Decimal)
}

func (t venueTerms) price(exit money.Decimal) VenueExitTerms {
	drag := t.drag()
	return VenueExitTerms{
		DragBPS:        drag.String(),
		DragUSD:        exit.Mul(drag).Quo(money.Int(10000)).String(),
		MinimumUSD:     t.minimum.String(),
		SettlementDays: t.days,
	}
}

func (p *venueProfile) UnmarshalJSON(raw []byte) error {
	if !tier3Object(raw, map[string]any{
		"tier3_locked":              &p.locked,
		"owner_btc_floor":           &p.floor,
		"account_drawdown_halt_usd": &p.breaker,
		"cash_reserve_usd":          &p.reserve,
		"crypto":                    &p.crypto,
		"etf":                       &p.etf,
	}) {
		return errVenueEvidence
	}
	return nil
}

func (t *venueTerms) UnmarshalJSON(raw []byte) error {
	if !tier3Object(raw, map[string]any{
		"fee_bps":         &t.fee,
		"spread_bps":      &t.spread,
		"min_order_usd":   &t.minimum,
		"settlement_days": &t.days,
	}) || t.fee.Sign() < 0 || t.spread.Sign() < 0 || t.minimum.Sign() < 0 || t.drag().Cmp(money.Int(10000)) >= 0 {
		return errVenueEvidence
	}
	return nil
}
