package guard

import (
	"errors"
	"maps"
	"regexp"
	"time"

	"gelt/internal/money"
)

// T1Fixture models a separate synthetic ETF cash ledger with no opening lots.
// Times are supplied UTC instants. Amounts are net cash flows without a sign.
type T1Fixture struct {
	Synthetic, Tier3Locked bool
	AsOf, OpeningUSD       string
	NYSEHolidays           []string
	SettlementOnlyHolidays []string // Optional closures that still allow ETF trades.
	Trades                 []T1Trade
}

type T1Trade struct {
	ID, At, Asset, Symbol, Side string
	Qty, NetUSD, BuyID          string
}

type T1Report struct {
	Synthetic   bool        `json:"synthetic"`
	Tier3Locked bool        `json:"tier3_locked"`
	AsOf        string      `json:"as_of"`
	Settled     string      `json:"settled_usd"`
	Unsettled   string      `json:"unsettled_usd"`
	Sales       []T1Sale    `json:"etf_sales"`
	Lots        []T1Lot     `json:"etf_lots"`
	Findings    []T1Finding `json:"gfv_findings"`
	CryptoIDs   []string    `json:"excluded_crypto_spot_ids"`
}

type T1Sale struct {
	SaleID         string `json:"sale_id"`
	BuyID          string `json:"buy_id"`
	SettlementDate string `json:"settlement_date"`
	Proceeds       string `json:"proceeds_usd"`
	Unsettled      string `json:"remaining_unsettled_usd"`
}

type T1Lot struct {
	BuyID        string      `json:"buy_id"`
	Symbol       string      `json:"symbol"`
	RemainingQty string      `json:"remaining_qty"`
	Settled      string      `json:"settled_funding_usd"`
	Funding      []T1Funding `json:"unsettled_funding"`
}

type T1Funding struct {
	SaleID         string `json:"funding_sale_id"`
	SettlementDate string `json:"settlement_date"`
	USD            string `json:"usd"`
}

type T1Finding struct {
	Kind           string   `json:"kind"`
	SaleID         string   `json:"sale_id"`
	BuyID          string   `json:"buy_id"`
	FundingSaleIDs []string `json:"funding_sale_ids"`
}

var (
	errT1    = errors.New("invalid synthetic ETF cash ledger")
	t1ID     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,63}$`)
	t1ETF    = regexp.MustCompile(`^[A-Z][A-Z0-9.-]{0,14}$`)
	t1Crypto = regexp.MustCompile(`^[A-Z0-9]{2,15}/USD$`)
	t1UTC    = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(\.[0-9]{1,9})?Z$`)
)

func t1Instant(s string) (time.Time, error) {
	if !t1UTC.MatchString(s) {
		return time.Time{}, errT1
	}
	return time.Parse(time.RFC3339Nano, s)
}

func t1Amount(s string) (money.Decimal, error) {
	if _, err := money.ParseWireDecimal(s); err != nil {
		return money.Decimal{}, errT1
	}
	return money.Parse(s)
}

type t1Calendar map[string]bool

func (c t1Calendar) addHolidays(dates []string) error {
	for _, date := range dates {
		if _, err := time.Parse(time.DateOnly, date); err != nil || c[date] {
			return errT1
		}
		c[date] = true
	}
	return nil
}

func (c t1Calendar) open(day time.Time) bool {
	return day.Weekday() != time.Saturday && day.Weekday() != time.Sunday && !c[day.Format(time.DateOnly)]
}

func (c t1Calendar) next(day time.Time) (string, error) {
	for {
		day = day.AddDate(0, 0, 1)
		if day.Year() > 9999 {
			return "", errT1
		}
		if c.open(day) {
			return day.Format(time.DateOnly), nil
		}
	}
}

type t1Book struct {
	report T1Report
	cash   money.Decimal
	// These balances correspond to the report's sales and lots, in trade order.
	buckets      []money.Decimal
	shares       []money.Decimal
	lotIndex     map[string]int
	firstPending int
}

// Only the unspent balance matures. A funding tag survives consumption of its
// bucket and is checked against the original settlement date at every disposal.
func (b *t1Book) settle(date string) {
	for b.firstPending < len(b.buckets) {
		i := b.firstPending
		if b.report.Sales[i].SettlementDate > date {
			break
		}
		b.cash = b.cash.Add(b.buckets[i])
		b.buckets[i] = money.Decimal{}
		b.firstPending++
	}
}

func (b *t1Book) buy(t T1Trade, qty, cost money.Decimal) error {
	if t.BuyID != "" {
		return errT1
	}
	paid := cost
	if paid.Cmp(b.cash) > 0 {
		paid = b.cash
	}
	b.cash = b.cash.Sub(paid)
	lot := T1Lot{BuyID: t.ID, Symbol: t.Symbol, Settled: paid.String(), Funding: []T1Funding{}}
	need := cost.Sub(paid)
	for i := b.firstPending; i < len(b.buckets) && need.Sign() > 0; i++ {
		used := b.buckets[i]
		if used.IsZero() {
			continue
		}
		if used.Cmp(need) > 0 {
			used = need
		}
		sale := b.report.Sales[i]
		lot.Funding = append(lot.Funding, T1Funding{sale.SaleID, sale.SettlementDate, used.String()})
		b.buckets[i] = b.buckets[i].Sub(used)
		need = need.Sub(used)
	}
	if !need.IsZero() {
		return errT1
	}
	b.lotIndex[t.ID] = len(b.shares)
	b.shares = append(b.shares, qty)
	b.report.Lots = append(b.report.Lots, lot)
	return nil
}

func (b *t1Book) sell(t T1Trade, qty, proceeds money.Decimal, date, due string) error {
	i, ok := b.lotIndex[t.BuyID]
	if !ok || b.report.Lots[i].Symbol != t.Symbol || qty.Cmp(b.shares[i]) > 0 {
		return errT1
	}
	b.shares[i] = b.shares[i].Sub(qty)
	finding := T1Finding{Kind: "GFV", BuyID: t.BuyID, SaleID: t.ID}
	for _, source := range b.report.Lots[i].Funding {
		if date < source.SettlementDate {
			finding.FundingSaleIDs = append(finding.FundingSaleIDs, source.SaleID)
		}
	}
	if len(finding.FundingSaleIDs) > 0 {
		b.report.Findings = append(b.report.Findings, finding)
	}
	b.report.Sales = append(b.report.Sales, T1Sale{
		SaleID: t.ID, BuyID: t.BuyID, SettlementDate: due, Proceeds: proceeds.String(),
	})
	b.buckets = append(b.buckets, proceeds)
	return nil
}

// AuditT1 replays a complete fixture or returns no report. A finding describes
// a modeled event, never a decision on actual account eligibility.
func AuditT1(f T1Fixture) (T1Report, error) {
	var empty T1Report
	ny, err := time.LoadLocation("America/New_York")
	if err != nil || !f.Synthetic || !f.Tier3Locked || f.NYSEHolidays == nil || len(f.Trades) == 0 {
		return empty, errT1
	}
	asOf, err := t1Instant(f.AsOf)
	if err != nil || asOf.IsZero() {
		return empty, errT1
	}
	trading := t1Calendar{}
	if err := trading.addHolidays(f.NYSEHolidays); err != nil {
		return empty, err
	}
	settlement := maps.Clone(trading)
	if err := settlement.addHolidays(f.SettlementOnlyHolidays); err != nil {
		return empty, err
	}
	opening, err := t1Amount(f.OpeningUSD)
	if err != nil || opening.Sign() < 0 {
		return empty, errT1
	}
	book := t1Book{cash: opening, lotIndex: make(map[string]int), report: T1Report{
		Synthetic: true, Tier3Locked: true, AsOf: f.AsOf, Sales: []T1Sale{}, Lots: []T1Lot{},
		Findings: []T1Finding{}, CryptoIDs: []string{},
	}}
	seen := make(map[string]bool)
	var last time.Time
	for _, t := range f.Trades {
		at, err := t1Instant(t.At)
		qty, qtyErr := t1Amount(t.Qty)
		usd, usdErr := t1Amount(t.NetUSD)
		if err != nil || !at.After(last) || at.After(asOf) || !t1ID.MatchString(t.ID) || seen[t.ID] ||
			qtyErr != nil || qty.Sign() <= 0 || usdErr != nil || usd.Sign() <= 0 || t.Side != "BUY" && t.Side != "SELL" {
			return empty, errT1
		}
		last, seen[t.ID] = at, true
		if t.Asset == "CRYPTO_SPOT" {
			if !t1Crypto.MatchString(t.Symbol) || t.BuyID != "" {
				return empty, errT1
			}
			book.report.CryptoIDs = append(book.report.CryptoIDs, t.ID)
			continue
		}
		day := at.In(ny)
		if t.Asset != "ETF" || !t1ETF.MatchString(t.Symbol) || !trading.open(day) {
			return empty, errT1
		}
		date := day.Format(time.DateOnly)
		book.settle(date)
		if t.Side == "BUY" {
			if book.buy(t, qty, usd) != nil {
				return empty, errT1
			}
		} else {
			due, err := settlement.next(day)
			if err != nil || book.sell(t, qty, usd, date, due) != nil {
				return empty, errT1
			}
		}
	}
	book.settle(asOf.In(ny).Format(time.DateOnly))
	var pending money.Decimal
	for i, balance := range book.buckets {
		book.report.Sales[i].Unsettled = balance.String()
		pending = pending.Add(balance)
	}
	for i, balance := range book.shares {
		book.report.Lots[i].RemainingQty = balance.String()
	}
	book.report.Settled, book.report.Unsettled = book.cash.String(), pending.String()
	return book.report, nil
}
