package barbellpaper

import (
	"regexp"
	"strings"
	"time"

	"gelt/internal/money"
)

// A fixture starts immediately before one distribution. The only price
// movement is the ex-date drop. The owner lot is outside strategy NAV.
type dividendFixture struct {
	Schema   string         `json:"schema"`
	Locked   bool           `json:"tier3_locked"`
	Latched  bool           `json:"breaker_latched"`
	OwnerBTC string         `json:"owner_btc"`
	Reserve  string         `json:"reserve_cash"`
	Free     string         `json:"settled_free_cash"`
	Symbol   string         `json:"symbol"`
	Shares   string         `json:"shares"`
	Basis    string         `json:"price_basis"`
	Before   string         `json:"before_mark"`
	Ex       string         `json:"ex_mark"`
	PerShare string         `json:"distribution_per_share"`
	ExDate   string         `json:"ex_date"`
	AsOf     string         `json:"as_of"`
	Daily    []dailySweep   `json:"daily_sweep_usd"`
	Credits  []postedCredit `json:"credits"`
}

type dailySweep struct {
	Date string `json:"date"`
	USD  string `json:"usd"`
}

type postedCredit struct {
	ID        string `json:"activity_id"`
	Kind      string `json:"type"`
	Confirmed bool   `json:"confirmed"`
	Date      string `json:"posted_on"`
	Symbol    string `json:"symbol"`
	Period    string `json:"period"` // DIV ex-date or USD sweep statement month
	USD       string `json:"usd"`
}

// DividendSettlementAudit reports a funding check only. Neither verdict
// creates an order or changes the persistent breaker.
type DividendSettlementAudit struct {
	Schema         string `json:"schema"`
	Locked         bool   `json:"tier3_locked"`
	OwnerFloor     string `json:"owner_btc_floor"`
	Reserve        string `json:"reserve_cash"`
	Latched        bool   `json:"breaker_latched"`
	BeforeNAV      string `json:"before_nav"`
	ExNAV          string `json:"ex_nav"`
	ExValue        string `json:"ex_etf_value"`
	Entitlement    string `json:"dividend_earned"`
	DividendPosted string `json:"dividend_posted"`
	Receivable     string `json:"dividend_receivable"`
	SweepEarned    string `json:"sweep_earned"`
	SweepPosted    string `json:"sweep_posted"`
	SweepAccrued   string `json:"sweep_unposted"`
	UniqueCredits  int    `json:"unique_credits"`
	NAV            string `json:"nav"`
	Free           string `json:"settled_free_cash"`
	Entry          string `json:"crypto_entry"`
	Fee            string `json:"fee"`
	Required       string `json:"required_cash"`
	Shortfall      string `json:"shortfall"`
	Verdict        string `json:"verdict"`
}

type settlementLedger struct {
	free, reserve, before, marked, earned money.Decimal
	divPaid, accrued, posted              money.Decimal
	months                                map[string]money.Decimal
	seen                                  map[string]postedCredit
}

var creditIdentity = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)

// Keep sub-cent accruals and fractional entitlements exact. Posted USD
// and opening cash use the stricter two-place account representation.
func settlementAmount(text string) (money.Decimal, bool) {
	_, fraction, _ := strings.Cut(text, ".")
	if len(fraction) > 9 {
		return money.Decimal{}, false
	}
	d, ok := amount(text, len(fraction))
	return d, ok && d.Sign() > 0
}

func settlementUSD(d money.Decimal) string {
	_, fraction, _ := strings.Cut(d.String(), ".")
	if len(fraction) > 2 {
		return d.String()
	}
	return d.Fixed(2)
}

func settlementDay(day string) bool {
	date, err := time.Parse(time.DateOnly, day)
	return err == nil && date.Year() > 0
}

func (f dividendFixture) open() (settlementLedger, error) {
	free, cashOK := amount(f.Free, 2)
	shares, sharesOK := settlementAmount(f.Shares)
	before, beforeOK := settlementAmount(f.Before)
	ex, exOK := settlementAmount(f.Ex)
	perShare, rateOK := settlementAmount(f.PerShare)
	if f.Schema != "gelt.synthetic.dividend_settlement.v1" || !f.Locked ||
		f.OwnerBTC != OwnerBTCFloor || f.Reserve != "50.00" || !cashOK ||
		(f.Symbol != "BIL" && !isETF(f.Symbol)) || f.Basis != "unadjusted" ||
		!sharesOK || !beforeOK || !exOK || !rateOK || before != ex.Add(perShare) ||
		!settlementDay(f.ExDate) || !settlementDay(f.AsOf) || f.AsOf < f.ExDate ||
		f.Daily == nil || f.Credits == nil {
		return settlementLedger{}, errInput
	}
	return settlementLedger{
		free: free, reserve: money.Int(50), before: shares.Mul(before),
		marked: shares.Mul(ex), earned: shares.Mul(perShare),
		months: make(map[string]money.Decimal), seen: make(map[string]postedCredit),
	}, nil
}

func (l *settlementLedger) accrue(f dividendFixture) error {
	var previous string
	for _, row := range f.Daily {
		value, ok := settlementAmount(row.USD)
		if !ok || !settlementDay(row.Date) || row.Date <= previous ||
			row.Date < f.ExDate || row.Date > f.AsOf {
			return errInput
		}
		month := row.Date[:7]
		l.months[month] = l.months[month].Add(value)
		l.accrued = l.accrued.Add(value)
		previous = row.Date
	}
	return nil
}

// Match confirmations to outstanding claims. Identical activity redelivery
// is inert. A changed payload under an existing ID invalidates the audit.
func (l *settlementLedger) post(f dividendFixture, row postedCredit) error {
	if prior, found := l.seen[row.ID]; found {
		if row != prior {
			return errInput
		}
		return nil
	}
	value, ok := amount(row.USD, 2)
	if !ok || value.IsZero() || !row.Confirmed || !creditIdentity.MatchString(row.ID) ||
		!settlementDay(row.Date) || row.Date < f.ExDate || row.Date > f.AsOf {
		return errInput
	}
	switch row.Kind {
	case "DIV":
		if row.Symbol != f.Symbol || row.Period != f.ExDate || value.Cmp(l.earned.Sub(l.divPaid)) > 0 {
			return errInput
		}
		l.divPaid = l.divPaid.Add(value)
	case "SWEEP":
		// One statement closes one month's exact sum, no earlier than
		// its last day. A second ID cannot post the closed month again.
		start, err := time.Parse("2006-01", row.Period)
		if err != nil || row.Symbol != "USD" || value != l.months[row.Period] ||
			row.Date < start.AddDate(0, 1, -1).Format(time.DateOnly) {
			return errInput
		}
		delete(l.months, row.Period)
		l.posted = l.posted.Add(value)
	default:
		return errInput
	}
	l.seen[row.ID] = row
	l.free = l.free.Add(value)
	return nil
}

// AuditDividendSettlement replays a complete synthetic USD fixture from
// scratch. Accrual increases economic NAV once. Posting transfers a claim
// to free cash without changing NAV or undoing a previously tripped stop.
func AuditDividendSettlement(raw []byte) (DividendSettlementAudit, error) {
	var f dividendFixture
	if len(raw) > 4<<20 || !canonical(raw, &f) {
		return DividendSettlementAudit{}, errInput
	}
	l, err := f.open()
	if err != nil || l.accrue(f) != nil {
		return DividendSettlementAudit{}, errInput
	}
	before := l.free.Add(l.reserve).Add(l.before)
	ex := l.free.Add(l.reserve).Add(l.marked).Add(l.earned)
	for _, row := range f.Credits {
		if err := l.post(f, row); err != nil {
			return DividendSettlementAudit{}, err
		}
	}
	receivable := l.earned.Sub(l.divPaid)
	unposted := l.accrued.Sub(l.posted)
	nav := l.free.Add(l.reserve).Add(l.marked).Add(receivable).Add(unposted)
	if before != ex || nav != before.Add(l.accrued) {
		return DividendSettlementAudit{}, errInput
	}

	entry := money.Int(150)
	fee := entry.Mul(money.Int(50)).Quo(money.Int(10000))
	required := entry.Add(fee)
	shortfall := positive(required.Sub(l.free))
	latched := f.Latched || before.Cmp(money.Int(425)) <= 0
	verdict := "FUNDED_DRY_RUN"
	if latched || !shortfall.IsZero() {
		verdict = "DEFER"
	}
	return DividendSettlementAudit{
		Schema: "gelt.synthetic.dividend_settlement_audit.v1", Locked: true,
		OwnerFloor: OwnerBTCFloor, Reserve: f.Reserve, Latched: latched,
		BeforeNAV: settlementUSD(before), ExNAV: settlementUSD(ex), ExValue: settlementUSD(l.marked),
		Entitlement: settlementUSD(l.earned), DividendPosted: settlementUSD(l.divPaid),
		Receivable: settlementUSD(receivable), SweepEarned: settlementUSD(l.accrued),
		SweepPosted: settlementUSD(l.posted), SweepAccrued: settlementUSD(unposted),
		UniqueCredits: len(l.seen), NAV: settlementUSD(nav), Free: settlementUSD(l.free),
		Entry: settlementUSD(entry), Fee: settlementUSD(fee), Required: settlementUSD(required),
		Shortfall: settlementUSD(shortfall), Verdict: verdict,
	}, nil
}
