package execsim

import (
	"errors"
	"regexp"
	"strconv"
	"time"

	"gelt/internal/money"
)

// OptionsSpreadFixture binds the entire tape to a single 1:1 package.
// Each side has the same positive count of standard 100-share contracts.
type OptionsSpreadFixture struct {
	Synthetic, Tier3Locked, ShadowOnly bool
	OptionsLiveUnlockUSD               string
	LongOCC, ShortOCC                  string
	Contracts                          int64
	CloseDTE                           int
	Commission, Regulatory             string
	Frames                             []OptionsSpreadFrame
}

type OptionsSpreadFrame struct {
	Date                                 string
	LongBid, LongAsk, ShortBid, ShortAsk string
}

type SpreadExecution struct {
	Date     string `json:"utc_date"`
	DTE      int    `json:"dte"`
	LongUSD  string `json:"long_usd_per_share"`
	ShortUSD string `json:"short_usd_per_share"`
	TotalUSD string `json:"total_usd"`
}

type SpreadFeeTier struct {
	Multiplier int    `json:"multiplier"`
	Commission string `json:"commission_usd"`
	Regulatory string `json:"regulatory_usd"`
	Fees       string `json:"round_trip_fees_usd"`
	MaxLoss    string `json:"max_loss_usd"`
	MaxProfit  string `json:"max_profit_usd"`
	NetPnL     string `json:"net_pnl_usd"`
}

type OptionsSpreadReport struct {
	Schema               string           `json:"schema"`
	Synthetic            bool             `json:"synthetic"`
	Tier3Locked          bool             `json:"tier3_locked"`
	ShadowOnly           bool             `json:"shadow_only"`
	OptionsLiveUnlockUSD string           `json:"options_live_unlock_usd"`
	Route                string           `json:"route"`
	Status               string           `json:"status"`
	LongOCC              string           `json:"long_occ"`
	ShortOCC             string           `json:"short_occ"`
	Contracts            int64            `json:"contracts"`
	CloseDTE             int              `json:"close_dte"`
	CloseReason          string           `json:"close_reason"`
	Entry                SpreadExecution  `json:"entry_debit"`
	Exit                 SpreadExecution  `json:"exit_credit"`
	GrossPnL             string           `json:"gross_pnl_usd"`
	Tiers                [3]SpreadFeeTier `json:"fee_stress"`
}

var (
	errSpreadFixture = errors.New("invalid synthetic debit vertical")
	spreadOCC        = regexp.MustCompile(`^(SPY|QQQ|IBIT)([0-9]{6})([CP])([0-9]{8})$`)
)

// Compact, unadjusted OCC identifiers only. Strike integers are mills.
func (f OptionsSpreadFixture) vertical() (time.Time, money.Decimal, error) {
	a, b := spreadOCC.FindStringSubmatch(f.LongOCC), spreadOCC.FindStringSubmatch(f.ShortOCC)
	if a == nil || b == nil || a[1] != b[1] || a[2] != b[2] || a[3] != b[3] {
		return time.Time{}, money.Decimal{}, errSpreadFixture
	}
	expiry, err := time.Parse("20060102", "20"+a[2])
	long, _ := strconv.ParseInt(a[4], 10, 64)
	short, _ := strconv.ParseInt(b[4], 10, 64)
	width := money.Int(short).Sub(money.Int(long))
	if a[3] == "P" {
		width = money.Int(0).Sub(width)
	}
	if err != nil || long == 0 || short == 0 || width.Sign() <= 0 {
		return time.Time{}, money.Decimal{}, errSpreadFixture
	}
	return expiry, width.Quo(money.Int(1000)), nil
}

func spreadPrice(text string) (money.Decimal, error) {
	if !feeDecimal.MatchString(text) {
		return money.Decimal{}, errSpreadFixture
	}
	return money.Parse(text)
}

// Same ask-relative and absolute limits as the indicative options book.
// Cross multiplication keeps the 25% boundary exact.
func spreadMarket(bidText, askText string) (money.Decimal, money.Decimal, error) {
	bid, be := spreadPrice(bidText)
	ask, ae := spreadPrice(askText)
	width := ask.Sub(bid)
	if be != nil || ae != nil || bid.Sign() <= 0 || width.Sign() < 0 ||
		width.Cmp(money.MustParse("0.50")) > 0 || width.Mul(money.Int(4)).Cmp(ask) > 0 {
		return money.Decimal{}, money.Decimal{}, errSpreadFixture
	}
	return bid, ask, nil
}

// SimulateOptionsSpread prices one invented package. Never price a missed
// close from a later observation, interpolate, or create a second position.
func SimulateOptionsSpread(f OptionsSpreadFixture) (OptionsSpreadReport, error) {
	var invalid OptionsSpreadReport
	if !f.Synthetic || !f.Tier3Locked || !f.ShadowOnly || f.OptionsLiveUnlockUSD != "2500.00" ||
		f.Contracts < 1 || f.CloseDTE < 2 || f.CloseDTE >= 45 || len(f.Frames) < 2 || len(f.Frames) > 45 {
		return invalid, errSpreadFixture
	}
	expiry, width, err := f.vertical()
	commission, ce := spreadPrice(f.Commission)
	regulatory, re := spreadPrice(f.Regulatory)
	if err != nil || ce != nil || re != nil {
		return invalid, errSpreadFixture
	}
	r := OptionsSpreadReport{
		Schema: "gelt.execsim.options_spread.v1", Synthetic: true, Tier3Locked: true, ShadowOnly: true,
		OptionsLiveUnlockUSD: "2500.00", Route: "ROUTE_SHADOW_ONLY", Status: "NOT_QUALIFIED",
		LongOCC: f.LongOCC, ShortOCC: f.ShortOCC, Contracts: f.Contracts, CloseDTE: f.CloseDTE,
	}
	count := money.Int(f.Contracts)
	shares := count.Mul(money.Int(100))
	var previous time.Time
	var debit, credit money.Decimal
	for j, q := range f.Frames {
		date, err := time.Parse(time.DateOnly, q.Date)
		lb, la, le := spreadMarket(q.LongBid, q.LongAsk)
		sb, sa, se := spreadMarket(q.ShortBid, q.ShortAsk)
		if err != nil || !date.After(previous) || !date.Before(expiry) || le != nil || se != nil {
			return invalid, errSpreadFixture
		}
		previous = date
		dte := int(expiry.Sub(date) / (24 * time.Hour))
		mark := lb.Sub(sa)
		// Overlapping leg markets can cost money to cross on exit.
		// Reject only a package quoted entirely outside [0, width].
		if la.Cmp(sb) < 0 || mark.Cmp(width) > 0 {
			return invalid, errSpreadFixture
		}
		if j == 0 {
			entry := la.Sub(sb)
			if dte < 14 || dte > 45 || dte <= f.CloseDTE || entry.Sign() <= 0 || entry.Cmp(width) >= 0 {
				return invalid, errSpreadFixture
			}
			debit = entry.Mul(shares)
			r.Entry = SpreadExecution{q.Date, dte, la.String(), sb.String(), debit.String()}
			continue
		}
		if r.CloseReason != "" {
			continue
		}
		switch {
		case dte < f.CloseDTE:
			return invalid, errSpreadFixture
		case dte == f.CloseDTE:
			r.CloseReason = "CLOSE_DTE"
		case j == len(f.Frames)-1:
			r.CloseReason = "END_OF_FIXTURE"
		default:
			continue
		}
		credit = mark.Mul(shares)
		r.Exit = SpreadExecution{q.Date, dte, lb.String(), sa.String(), credit.String()}
	}
	gross := credit.Sub(debit)
	r.GrossPnL = gross.String()
	for i := range r.Tiers {
		// Two legs on both sides. Fees are per contract, not per share.
		legs := count.Mul(money.Int(4)).Mul(money.Int(int64(i + 1)))
		c, reg := commission.Mul(legs), regulatory.Mul(legs)
		fees := c.Add(reg)
		cost := debit.Add(fees)
		loss := cost
		if credit.Sign() < 0 {
			loss = loss.Sub(credit)
		}
		if loss.Cmp(money.Int(250)) > 0 {
			return invalid, errSpreadFixture
		}
		r.Tiers[i] = SpreadFeeTier{
			Multiplier: i + 1, Commission: c.String(), Regulatory: reg.String(), Fees: fees.String(),
			MaxLoss: loss.String(), MaxProfit: width.Mul(shares).Sub(cost).String(), NetPnL: gross.Sub(fees).String(),
		}
	}
	return r, nil
}
