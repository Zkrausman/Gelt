package barbellpaper

import (
	"encoding/json"

	"gelt/internal/money"
)

const (
	TAFHold     = "HOLD_MISSING_FEE_PROVENANCE"
	tafPerTrade = "per_trade"
	tafEOD      = "eod_aggregate"
	tafCeiling  = "ceil_cent"
)

// A synthetic fixture covers the entire sell-side population for one ETF
// on one day. No account, statement or current fee schedule is consulted.
type tafExit struct {
	Schema     string          `json:"schema"`
	Locked     bool            `json:"tier3_locked"`
	Reserve    string          `json:"reserve_cash"`
	Breaker    string          `json:"breaker_usd"`
	OwnerFloor string          `json:"owner_btc_floor"`
	Symbol     string          `json:"symbol"`
	Side       string          `json:"side"`
	Fills      []tafFill       `json:"fills"`
	Provenance json.RawMessage `json:"fee_provenance,omitempty"`
}

type tafFill struct {
	ID    string `json:"fill_id"`
	Qty   string `json:"shares"`
	Price string `json:"price_usd"`
}

type tafProvenance struct {
	Day         string          `json:"trade_date"`
	Rate        string          `json:"rate_usd_per_share"`
	Grouping    string          `json:"grouping"`
	Rounding    string          `json:"rounding"`
	Assignments []tafAssignment `json:"assignments"`
}

type tafAssignment struct {
	Fill  string `json:"fill_id"`
	Trade string `json:"trade_id"`
}

// TAFRoundingAudit omits the entire comparison on a provenance hold.
// Numerically equal outcomes do not establish which rule was used.
type TAFRoundingAudit struct {
	Schema     string         `json:"schema"`
	Locked     bool           `json:"tier3_locked"`
	Reserve    string         `json:"reserve_cash"`
	Breaker    string         `json:"breaker_usd"`
	OwnerFloor string         `json:"owner_btc_floor"`
	Verdict    string         `json:"verdict"`
	Comparison *TAFComparison `json:"comparison,omitempty"`
}

type TAFComparison struct {
	Symbol    string `json:"symbol"`
	Day       string `json:"trade_date"`
	Fills     int    `json:"fill_count"`
	Trades    int    `json:"trade_count"`
	Shares    string `json:"shares"`
	Notional  string `json:"exit_usd"`
	Rate      string `json:"rate_usd_per_share"`
	Grouping  string `json:"grouping"`
	Rounding  string `json:"rounding"`
	Unrounded string `json:"unrounded_usd"`
	PerTrade  string `json:"per_trade_usd"`
	EOD       string `json:"eod_aggregate_usd"`
	Delta     string `json:"delta_usd"`
	DeltaBPS  string `json:"delta_bps"`
	Selected  string `json:"selected_fee_usd"`
}

type tafBook struct {
	quantities map[string]money.Decimal
	shares     money.Decimal
	notional   money.Decimal
}

func (f tafExit) book() (tafBook, error) {
	if f.Schema != "gelt.synthetic.taf_rounding.v1" || !f.Locked ||
		f.Reserve != "50.00" || f.Breaker != "425.00" || f.OwnerFloor != OwnerBTCFloor ||
		!isETF(f.Symbol) || f.Side != "sell" || len(f.Fills) == 0 || len(f.Fills) > 4096 {
		return tafBook{}, errInput
	}
	b := tafBook{quantities: make(map[string]money.Decimal, len(f.Fills))}
	for _, fill := range f.Fills {
		qty, validQty := settlementAmount(fill.Qty)
		price, validPrice := settlementAmount(fill.Price)
		_, duplicate := b.quantities[fill.ID]
		if !creditIdentity.MatchString(fill.ID) || duplicate || !validQty || !validPrice {
			return tafBook{}, errInput
		}
		b.quantities[fill.ID] = qty
		b.shares = b.shares.Add(qty)
		b.notional = b.notional.Add(qty.Mul(price))
	}
	return b, nil
}

// Require an explicit partition even for an EOD selection. The comparison
// needs both populations, and a fill ID alone is never a trade ID.
func (b tafBook) partition(rows []tafAssignment) (map[string]money.Decimal, bool) {
	if len(rows) != len(b.quantities) {
		return nil, false
	}
	seen := make(map[string]bool, len(rows))
	trades := make(map[string]money.Decimal)
	for _, row := range rows {
		qty, known := b.quantities[row.Fill]
		if !known || seen[row.Fill] || !creditIdentity.MatchString(row.Trade) {
			return nil, false
		}
		seen[row.Fill] = true
		trades[row.Trade] = trades[row.Trade].Add(qty)
	}
	return trades, true
}

// Inputs are positive. Advance by one cent only for a nonzero remainder.
func tafCeilCent(raw money.Decimal) money.Decimal {
	cents := floor(raw, 2)
	if cents != raw {
		cents = cents.Add(money.MustParse("0.01"))
	}
	return cents
}

func (b tafBook) compare(symbol string, p tafProvenance) *TAFComparison {
	rate, valid := settlementAmount(p.Rate)
	if !valid || rate.Cmp(money.MustParse("0.01")) >= 0 || !settlementDay(p.Day) ||
		p.Rounding != tafCeiling || (p.Grouping != tafPerTrade && p.Grouping != tafEOD) {
		return nil
	}
	trades, ok := b.partition(p.Assignments)
	if !ok {
		return nil
	}

	var perTrade money.Decimal
	for _, shares := range trades {
		perTrade = perTrade.Add(tafCeilCent(shares.Mul(rate)))
	}
	raw := b.shares.Mul(rate)
	eod := tafCeilCent(raw)
	selected := eod
	if p.Grouping == tafPerTrade {
		selected = perTrade
	}
	delta := perTrade.Sub(eod)
	// Use the entire executed notional, preserving sub-cent fill products.
	bps := delta.Mul(money.Int(10000)).Quo(b.notional)
	return &TAFComparison{
		Symbol: symbol, Day: p.Day, Fills: len(b.quantities), Trades: len(trades),
		Shares: b.shares.String(), Notional: settlementUSD(b.notional),
		Rate: p.Rate, Grouping: p.Grouping, Rounding: p.Rounding, Unrounded: raw.String(),
		PerTrade: perTrade.Fixed(2), EOD: eod.Fixed(2), Delta: delta.Fixed(2),
		DeltaBPS: bps.Fixed(4), Selected: selected.Fixed(2),
	}
}

// AuditTAFRounding verifies a local synthetic exit. Structural errors in
// the exit fail the audit. Uncertain fee metadata yields a report with no
// fee selection, including when duplicate keys would otherwise win on decode.
func AuditTAFRounding(raw []byte) (TAFRoundingAudit, error) {
	var f tafExit
	if len(raw) > 4<<20 || json.Unmarshal(raw, &f) != nil {
		return TAFRoundingAudit{}, errInput
	}
	b, err := f.book()
	if err != nil {
		return TAFRoundingAudit{}, err
	}
	report := TAFRoundingAudit{
		Schema: "gelt.synthetic.taf_rounding_audit.v1", Locked: true,
		Reserve: f.Reserve, Breaker: f.Breaker, OwnerFloor: OwnerBTCFloor, Verdict: TAFHold,
	}
	var p tafProvenance
	var envelope tafExit
	if !canonical(raw, &envelope) || !canonical(f.Provenance, &p) {
		return report, nil
	}
	report.Comparison = b.compare(f.Symbol, p)
	if report.Comparison != nil {
		report.Verdict = "VERIFIED_SYNTHETIC"
	}
	return report, nil
}
