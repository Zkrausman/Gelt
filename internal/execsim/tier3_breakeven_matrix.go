package execsim

import (
	"cmp"
	"slices"

	"gelt/internal/money"
)

// BreakevenProfile describes two hypothetical fills at the same venue and
// tier. For a debit vertical NotionalUSD is one complete two-leg package.
type BreakevenProfile struct {
	ID             string `json:"id"`
	Market         string `json:"market"`
	NotionalUSD    string `json:"notional_usd"`
	SpreadBPS      string `json:"spread_bps"`
	MakerOffsetBPS string `json:"maker_offset_bps"`
	MakerBPS       string `json:"maker_bps"`
	TakerBPS       string `json:"taker_bps"`
	ContractFeeUSD string `json:"contract_fee_usd"`
}

type BreakevenFixture struct {
	Synthetic, Tier3Locked, ShadowOnly bool
	OptionsLiveUnlockUSD               string
	Profiles                           []BreakevenProfile
}

type BreakevenMatrix struct {
	Schema               string         `json:"schema"`
	Synthetic            bool           `json:"synthetic"`
	Tier3Locked          bool           `json:"tier3_locked"`
	ShadowOnly           bool           `json:"shadow_only"`
	OptionsLiveUnlockUSD string         `json:"options_live_unlock_usd"`
	LiveAllocated        string         `json:"live_allocated"`
	Route                string         `json:"route"`
	Status               string         `json:"status"`
	Rows                 []BreakevenRow `json:"rows"`
}

type BreakevenRow struct {
	Profile    BreakevenProfile `json:"profile"`
	AccountUSD string           `json:"account_usd"`
	Maker      BreakevenPath    `json:"maker"`
	Taker      BreakevenPath    `json:"taker"`
}

type BreakevenPath struct {
	FeesUSD        string `json:"round_trip_fees_usd"`
	SpreadUSD      string `json:"spread_drag_usd"`
	CostUSD        string `json:"total_cost_usd"`
	NetBasisUSD    string `json:"net_return_basis_usd"`
	FeeBPS         string `json:"round_trip_fee_bps"`
	SpreadBPS      string `json:"collar_spread_drag_bps"`
	GrossEdgeBPS   string `json:"required_gross_edge_bps"`
	AccountEdgeBPS string `json:"required_account_edge_bps"`
}

// A fixed USD spread symmetric about the midpoint cancels out of the
// combined percentage fee at a flat mark. A mark gain increases the exit
// fee. Keep the exact loss and net basis even when the quotient recurs.
func breakevenPath(n, account, feeBPS, fixedFees, dragBPS money.Decimal) BreakevenPath {
	rate := feeBPS.Quo(scale)
	fees := n.Mul(rate).Mul(money.Int(2)).Add(fixedFees)
	spread := n.Mul(dragBPS).Quo(scale)
	cost := fees.Add(spread)
	net := n.Mul(unit.Sub(rate))
	edge := cost.Mul(scale).Quo(net)
	return BreakevenPath{
		FeesUSD: fees.String(), SpreadUSD: spread.String(), CostUSD: cost.String(), NetBasisUSD: net.String(),
		FeeBPS: fees.Mul(scale).Quo(n).Fixed(12), SpreadBPS: dragBPS.Fixed(12),
		GrossEdgeBPS: edge.Fixed(12), AccountEdgeBPS: edge.Mul(n).Quo(account).Fixed(12),
	}
}

func (p BreakevenProfile) row() (BreakevenRow, error) {
	var n, spread, offset, maker, taker, contract money.Decimal
	for dst, text := range map[*money.Decimal]string{
		&n: p.NotionalUSD, &spread: p.SpreadBPS, &offset: p.MakerOffsetBPS,
		&maker: p.MakerBPS, &taker: p.TakerBPS, &contract: p.ContractFeeUSD,
	} {
		if !feeDecimal.MatchString(text) {
			return BreakevenRow{}, errFeeSchedule
		}
		value, err := money.Parse(text)
		if err != nil {
			return BreakevenRow{}, errFeeSchedule
		}
		*dst = value
	}
	if !feeID.MatchString(p.ID) || n.IsZero() || spread.Cmp(scale) >= 0 ||
		maker.Cmp(scale) >= 0 || taker.Cmp(scale) >= 0 || offset.Cmp(spread) >= 0 {
		return BreakevenRow{}, errFeeSchedule
	}

	account := money.Int(500)
	switch p.Market {
	case "alpaca_etf":
		if !maker.IsZero() || !taker.IsZero() || !contract.IsZero() ||
			n.Cmp(money.Int(100)) < 0 || n.Cmp(money.Int(MakerSleeveUSD)) > 0 {
			return BreakevenRow{}, errFeeSchedule
		}
	case "alpaca_crypto", "coinbase_advanced":
		if !contract.IsZero() || n.Cmp(money.Int(150)) < 0 || n.Cmp(money.Int(MakerSleeveUSD)) > 0 {
			return BreakevenRow{}, errFeeSchedule
		}
	case "debit_vertical":
		account = money.Int(2500)
		if !maker.IsZero() || !taker.IsZero() || n.Cmp(account) > 0 {
			return BreakevenRow{}, errFeeSchedule
		}
	default:
		return BreakevenRow{}, errFeeSchedule
	}

	// A maker rests offset bps inside its own touch on each side.
	// Crossing twice costs two half-spreads. A vertical pays four fees.
	passive := offset.Mul(money.Int(2)).Sub(spread)
	fixed := contract.Mul(money.Int(4))
	return BreakevenRow{
		Profile: p, AccountUSD: account.Fixed(2),
		Maker: breakevenPath(n, account, maker, fixed, passive),
		Taker: breakevenPath(n, account, taker, fixed, spread),
	}, nil
}

// Tier3BreakevenMatrix compares independent probes, never allocations. A
// partial or ambiguous venue comparison cannot produce a matrix receipt.
func Tier3BreakevenMatrix(f BreakevenFixture) (BreakevenMatrix, error) {
	if !f.Synthetic || !f.Tier3Locked || !f.ShadowOnly || f.OptionsLiveUnlockUSD != "2500.00" ||
		len(f.Profiles) < 5 || len(f.Profiles) > 32 {
		return BreakevenMatrix{}, errFeeSchedule
	}
	r := BreakevenMatrix{
		Schema: "gelt.execsim.tier3_breakeven_matrix.v1", Synthetic: true, Tier3Locked: true,
		ShadowOnly: true, OptionsLiveUnlockUSD: "2500.00", LiveAllocated: "0.00",
		Route: "ROUTE_SHADOW_ONLY", Status: "NOT_QUALIFIED",
	}
	ids, markets := map[string]bool{}, map[string]int{}
	for _, p := range f.Profiles {
		row, err := p.row()
		if err != nil || ids[p.ID] {
			return BreakevenMatrix{}, errFeeSchedule
		}
		ids[p.ID] = true
		markets[p.Market]++
		r.Rows = append(r.Rows, row)
	}
	if len(markets) != 4 || markets["coinbase_advanced"] < 2 {
		return BreakevenMatrix{}, errFeeSchedule
	}
	slices.SortFunc(r.Rows, func(a, b BreakevenRow) int { return cmp.Compare(a.Profile.ID, b.Profile.ID) })
	return r, nil
}
