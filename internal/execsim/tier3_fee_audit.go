package execsim

import (
	"errors"
	"regexp"
	"strings"

	"gelt/internal/money"
)

// FeeProfile is one synthetic venue/tier, never a rate obtained from a broker.
// A defined-risk unit is a whole debit package, priced in USD including the
// multiplier. ContractsPerUnit counts every contract on one side of the trade.
type FeeProfile struct {
	ID               string `json:"id"`
	Asset            string `json:"asset"`
	UnitUSD          string `json:"unit_usd"`
	LotStep          string `json:"lot_step"`
	MinimumUSD       string `json:"minimum_usd"`
	SpreadBPS        string `json:"spread_bps"`
	MakerBPS         string `json:"maker_bps"`
	TakerBPS         string `json:"taker_bps"`
	ContractsPerUnit int    `json:"contracts_per_unit"`
	ContractFeeUSD   string `json:"contract_fee_usd"`
}

type FeeAudit struct {
	Schema      string          `json:"schema"`
	Locked      bool            `json:"tier3_locked"`
	Synthetic   bool            `json:"synthetic"`
	Route       string          `json:"route"`
	Status      string          `json:"status"`
	AccountUSD  string          `json:"account_usd"`
	ReserveUSD  string          `json:"reserve_usd"`
	BreakerUSD  string          `json:"breaker_usd"`
	Floor       string          `json:"owner_btc_floor"`
	Comparisons []FeeComparison `json:"comparisons"`
}

type FeeComparison struct {
	Profile FeeProfile `json:"profile"`
	Rows    []FeeRow   `json:"rows"`
}

type FeeRow struct {
	TargetUSD   string        `json:"target_usd"`
	Quantity    string        `json:"rounded_quantity"`
	NotionalUSD string        `json:"rounded_notional_usd"`
	DustUSD     string        `json:"rounding_dust_usd"`
	Status      string        `json:"status"`
	Maker       *FeeRoundTrip `json:"maker"`
	Taker       *FeeRoundTrip `json:"taker"`
}

// At an unchanged mark, TotalUSD is the loss. NetUSD is the gain per
// unit of gross return after the proportional exit fee. These two exact
// values retain the threshold even when its bps representation recurs.
type FeeRoundTrip struct {
	FeesUSD      string `json:"round_trip_fees_usd"`
	SpreadUSD    string `json:"spread_usd"`
	TotalUSD     string `json:"total_cost_usd"`
	NetUSD       string `json:"net_return_basis_usd"`
	BreakevenBPS string `json:"breakeven_bps"`
}

var (
	feeID          = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,47}$`)
	feeDecimal     = regexp.MustCompile(`^(0|[1-9][0-9]{0,8})(\.[0-9]{1,12})?$`)
	errFeeSchedule = errors.New("invalid locked synthetic fee schedule")
)

type feeTerms struct {
	price, step, minimum, spread, maker, taker, perUnit money.Decimal
}

func (p FeeProfile) terms() (feeTerms, error) {
	var f feeTerms
	if !feeID.MatchString(p.ID) {
		return f, errFeeSchedule
	}
	for dst, text := range map[*money.Decimal]string{
		&f.price: p.UnitUSD, &f.step: p.LotStep, &f.minimum: p.MinimumUSD, &f.spread: p.SpreadBPS,
		&f.maker: p.MakerBPS, &f.taker: p.TakerBPS, &f.perUnit: p.ContractFeeUSD,
	} {
		if !feeDecimal.MatchString(text) {
			return f, errFeeSchedule
		}
		v, err := money.Parse(text)
		if err != nil {
			return f, errFeeSchedule
		}
		*dst = v
	}
	if f.price.IsZero() || f.step.IsZero() || f.spread.Cmp(scale) >= 0 ||
		f.maker.Cmp(scale) >= 0 || f.taker.Cmp(scale) >= 0 {
		return f, errFeeSchedule
	}
	switch p.Asset {
	case "crypto", "etf":
		if p.ContractsPerUnit != 0 || !f.perUnit.IsZero() || p.Asset == "crypto" && f.minimum.Cmp(money.Int(10)) < 0 {
			return f, errFeeSchedule
		}
		// The ETF fixture is zero commission. Its spread remains a cost.
		if p.Asset == "etf" && (!f.maker.IsZero() || !f.taker.IsZero()) {
			return f, errFeeSchedule
		}
	case "defined_risk":
		if p.ContractsPerUnit < 1 || p.ContractsPerUnit > 100 || strings.Contains(f.step.String(), ".") {
			return f, errFeeSchedule
		}
		f.perUnit = f.perUnit.Mul(money.Int(int64(p.ContractsPerUnit)))
	default:
		return f, errFeeSchedule
	}
	return f, nil
}

func (f feeTerms) row(target money.Decimal) (FeeRow, error) {
	// Fixed(0) rounds to nearest. Correct an upward rounding against the
	// exact quotient before multiplying back by a non-power-of-ten lot.
	lots := target.Quo(f.price.Mul(f.step))
	count, err := money.Parse(lots.Fixed(0))
	if err != nil {
		return FeeRow{}, errFeeSchedule
	}
	if count.Cmp(lots) > 0 {
		count = count.Sub(unit)
	}
	qty := count.Mul(f.step)
	n := qty.Mul(f.price)
	row := FeeRow{TargetUSD: target.String(), Quantity: qty.String(), NotionalUSD: n.String(), DustUSD: target.Sub(n).String()}
	switch {
	case qty.IsZero():
		row.Status = "NO_WHOLE_LOT"
	case n.Cmp(f.minimum) < 0:
		row.Status = "BELOW_MINIMUM"
	default:
		row.Status = "MODELED"
		spread := n.Mul(f.spread).Quo(scale)
		fixed := qty.Mul(f.perUnit)
		trip := func(bps money.Decimal) *FeeRoundTrip {
			rate := bps.Quo(scale)
			fees := n.Mul(rate).Add(fixed).Mul(money.Int(2))
			total := fees.Add(spread)
			net := n.Mul(unit.Sub(rate))
			return &FeeRoundTrip{FeesUSD: fees.String(), SpreadUSD: spread.String(), TotalUSD: total.String(),
				NetUSD: net.String(), BreakevenBPS: total.Mul(scale).Quo(net).Fixed(12)}
		}
		row.Maker, row.Taker = trip(f.maker), trip(f.taker)
	}
	return row, nil
}

// AuditTier3Fees compares independent gross notional probes. No balances,
// inventory or order permissions are inferred from a modeled row.
func AuditTier3Fees(locked, synthetic bool, profiles []FeeProfile) (FeeAudit, error) {
	if !locked || !synthetic || len(profiles) == 0 || len(profiles) > 32 {
		return FeeAudit{}, errFeeSchedule
	}
	report := FeeAudit{Schema: "gelt.execsim.tier3_fee_audit.v1", Locked: true, Synthetic: true,
		Route: "ROUTE_SHADOW_ONLY", Status: "NOT_QUALIFIED", AccountUSD: "500.00", ReserveUSD: "50.00",
		BreakerUSD: "425.00", Floor: dragFloor}
	seen := make(map[string]bool)
	for _, p := range profiles {
		f, err := p.terms()
		if err != nil || seen[p.ID] {
			return FeeAudit{}, errFeeSchedule
		}
		seen[p.ID] = true
		comparison := FeeComparison{Profile: p}
		for _, usd := range []int64{100, 150, 200, MakerSleeveUSD} {
			row, err := f.row(money.Int(usd))
			if err != nil {
				return FeeAudit{}, err
			}
			comparison.Rows = append(comparison.Rows, row)
		}
		report.Comparisons = append(report.Comparisons, comparison)
	}
	return report, nil
}
