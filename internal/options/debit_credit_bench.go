package options

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"time"

	"gelt/internal/etfshadow"
	"gelt/internal/money"
)

// DebitCreditReport compares opposite sides of identical indicative spreads.
// Neither account can borrow from the other or reuse an open premium.
type DebitCreditReport struct {
	StressLocks
	Schema      string                  `json:"schema"`
	Synthetic   bool                    `json:"synthetic"`
	Evidence    string                  `json:"evidence"`
	InputSHA256 string                  `json:"input_sha256"`
	Cash        money.Decimal           `json:"initial_cash_usd"`
	RiskCap     money.Decimal           `json:"risk_cap_usd"`
	Fee         money.Decimal           `json:"fee_per_leg_contract"`
	CloseDTE    int                     `json:"close_dte"`
	Sessions    int                     `json:"session_count"`
	Roots       []VerticalComparisonRow `json:"roots"`
	Aggregate   VerticalComparisonRow   `json:"aggregate"`
	DebitFree   money.Decimal           `json:"debit_free_cash_usd"`
	CreditFree  money.Decimal           `json:"credit_free_cash_usd"`
}

type VerticalComparisonRow struct {
	Root   string          `json:"root"`
	Debit  VerticalMetrics `json:"debit"`
	Credit VerticalMetrics `json:"credit"`
}

type VerticalMetrics struct {
	StressLocks
	Opportunities int            `json:"in_band_root_sessions"`
	Available     int            `json:"quoted_vertical_root_sessions"`
	Availability  *money.Decimal `json:"fill_availability_ratio"`
	Skipped       int            `json:"skipped_budget_count"`
	Due           int            `json:"scheduled_closes_due"`
	Closed        int            `json:"on_time_closes"`
	Compliance    *money.Decimal `json:"forced_close_compliance"`
	Open          int            `json:"open_count"`
	Collateral    money.Decimal  `json:"open_collateral_usd"`
	MaxLoss       money.Decimal  `json:"open_max_loss_usd"`
	Peak          money.Decimal  `json:"peak_collateral_usd"`
	Efficiency    *money.Decimal `json:"collateral_efficiency"`
	Fees          money.Decimal  `json:"fees_usd"`
	Drag          money.Decimal  `json:"natural_crossing_drag_usd"`
	Realized      money.Decimal  `json:"realized_pnl_usd"`
	Unrealized    money.Decimal  `json:"unrealized_pnl_usd"`
	Net           money.Decimal  `json:"net_pnl_usd"`
	MaxDD         money.Decimal  `json:"max_drawdown_pct"`
	Rolls         []VerticalRoll `json:"rolls,omitempty"`
}

// MarshalJSON rounds only dimensionless display fields. The account and
// all monetary fields retain Decimal precision, including open reserves.
func (m VerticalMetrics) MarshalJSON() ([]byte, error) {
	type exact VerticalMetrics
	var out struct {
		exact
		Availability *money.WireDecimal `json:"fill_availability_ratio"`
		Compliance   *money.WireDecimal `json:"forced_close_compliance"`
		Efficiency   *money.WireDecimal `json:"collateral_efficiency"`
		MaxDD        *money.WireDecimal `json:"max_drawdown_pct"`
	}
	out.exact = exact(m)
	for _, field := range []struct {
		value *money.Decimal
		dst   **money.WireDecimal
	}{
		{m.Availability, &out.Availability}, {m.Compliance, &out.Compliance},
		{m.Efficiency, &out.Efficiency}, {&m.MaxDD, &out.MaxDD},
	} {
		if field.value == nil {
			continue
		}
		wire, err := money.NewWireDecimal(*field.value, 18)
		if err != nil {
			return nil, err
		}
		*field.dst = &wire
	}
	return json.Marshal(out)
}

type VerticalRoll struct {
	BenchRoll
	Width      money.Decimal `json:"width_usd"`
	Collateral money.Decimal `json:"collateral_usd"`
	MaxLoss    money.Decimal `json:"max_loss_usd"`
}

// The two accounts share the candidate and schedule, even when only
// one can fund it. All monetary state below belongs to a single side.
type verticalAccount struct {
	total          *VerticalMetrics
	rows           []*VerticalMetrics
	free, reserved money.Decimal
	high           map[*VerticalMetrics]money.Decimal
	credit         bool
}

func ReplayDebitCreditBench(raw []byte, closeDTE int) (DebitCreditReport, error) {
	var zero DebitCreditReport
	var f rollFixture
	var w gateWire
	locks := StressLocks{"NOT_QUALIFIED", "ROUTE_SHADOW_ONLY", true, "2500.00", "0.00"}
	if closeDTE < 2 || closeDTE >= 45 || w.decode(raw, &f) != nil || w.incomplete || w.breach ||
		f.StressLocks != locks || !f.Synthetic || len(f.Spots) == 0 || len(f.Spots) > 3 ||
		len(f.Observations) < 2 || len(f.Observations) > 256 {
		return zero, errFixture
	}
	cash, err := money.Parse(f.Cash)
	if err != nil || !snapshotPrice.MatchString(f.Cash) || cash.Sign() <= 0 {
		return zero, errFixture
	}
	spots := make(map[string]money.Decimal)
	for root, price := range f.Spots {
		spot, err := money.Parse(price)
		if err != nil || !snapshotPrice.MatchString(price) || spot.Sign() <= 0 {
			return zero, errFixture
		}
		spots[root] = spot
	}
	terms, err := ParseContractTerms(f.Terms)
	if err != nil {
		return zero, errFixture
	}
	records, err := verticalSessions(f.Observations)
	if err != nil {
		return zero, err
	}
	calendar, err := etfshadow.Sessions(time.Date(2027, 12, 31, 23, 59, 59, 0, time.UTC))
	if err != nil {
		return zero, errFixture
	}
	r := DebitCreditReport{StressLocks: locks, Schema: "gelt.options.debit_credit_bench.v1", Synthetic: true,
		Evidence: "INDICATIVE_QUOTE_AVAILABILITY_ONLY", InputSHA256: fmt.Sprintf("%x", sha256.Sum256(raw)),
		Cash: cash, RiskCap: money.Int(250), Fee: money.MustParse("0.655"), CloseDTE: closeDTE, Sessions: len(records)}
	if cash.Cmp(r.RiskCap) < 0 {
		r.RiskCap = cash
	}
	r.Aggregate.Root = "ALL"
	for _, root := range slices.Sorted(maps.Keys(spots)) {
		r.Roots = append(r.Roots, VerticalComparisonRow{Root: root})
	}
	debit := verticalAccount{total: &r.Aggregate.Debit, free: cash, high: make(map[*VerticalMetrics]money.Decimal)}
	credit := verticalAccount{total: &r.Aggregate.Credit, free: cash, high: make(map[*VerticalMetrics]money.Decimal), credit: true}
	for i := range r.Roots {
		debit.rows = append(debit.rows, &r.Roots[i].Debit)
		credit.rows = append(credit.rows, &r.Roots[i].Credit)
	}
	for _, s := range records {
		chain, err := auditChain(s)
		if err != nil {
			return zero, errFixture
		}
		quotes := make(map[string]leg, len(chain))
		for _, q := range chain {
			if !terms.standard[q.OCC] {
				return zero, errFixture
			}
			if auditMarket(q) {
				quotes[q.OCC] = q.leg
			}
		}
		// Settle every root before either account can redeploy capital.
		for i := range r.Roots {
			if !debit.observe(i, s.At, quotes, r.Fee, closeDTE) || !credit.observe(i, s.At, quotes, r.Fee, closeDTE) {
				return zero, errFixture
			}
		}
		choices, err := matchedVerticals(chain, spots, s.At, calendar, closeDTE)
		if err != nil {
			return zero, err
		}
		for i, row := range r.Roots {
			pair, seen := choices[row.Root]
			if !seen || row.Debit.busy(s.At) || row.Credit.busy(s.At) {
				continue
			}
			debit.enter(i, pair, s.At, r.Fee, r.RiskCap)
			credit.enter(i, pair, s.At, r.Fee, r.RiskCap)
		}
		if !debit.reconcile(cash, r.RiskCap, r.Fee, locks) || !credit.reconcile(cash, r.RiskCap, r.Fee, locks) {
			return zero, errFixture
		}
	}
	r.DebitFree, r.CreditFree = debit.free, credit.free
	return r, nil
}

func verticalSessions(observations []rollObservation) ([]Snapshot, error) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		return nil, errFixture
	}
	records := make([]Snapshot, len(observations))
	for i, o := range observations {
		at, err := time.Parse(time.RFC3339Nano, o.At)
		if err != nil || at.UTC().Format(time.RFC3339Nano) != o.At || !benchHours(at.In(ny)) {
			return nil, errFixture
		}
		data, err := json.Marshal(chainRecord{Date: at.Format(time.DateOnly), Feed: "indicative", Quotes: o.Quotes})
		if err != nil {
			return nil, errFixture
		}
		records[i] = Snapshot{Name: fmt.Sprintf("%x.json", sha256.Sum256(data)), Data: data, At: at}
	}
	if !ConsecutiveSnapshotSessions(records) {
		return nil, errFixture
	}
	return records, nil
}

type matchedPair struct {
	near, far    leg
	width, debit money.Decimal
	deadline     time.Time
}

// Prefer the narrowest jointly priceable vertical, then the lowest debit.
// Chain order breaks ties. A bad intermediate strike cannot create neighbors.
func matchedVerticals(chain []entryLeg, spots map[string]money.Decimal, at time.Time, calendar []time.Time, closeDTE int) (map[string]matchedPair, error) {
	best := make(map[string]matchedPair)
	for i, q := range chain {
		spot, ok := spots[q.Root]
		if !ok || !entryExpiry(q.Expiry, at) {
			continue
		}
		target := q.Expiry.AddDate(0, 0, -closeDTE)
		if target.After(calendar[len(calendar)-1]) {
			return nil, errFixture
		}
		next, _ := slices.BinarySearchFunc(calendar, target.AddDate(0, 0, 1), time.Time.Compare)
		if next == 0 || !calendar[next-1].Truncate(24*time.Hour).After(at) {
			continue
		}
		prior := best[q.Root]
		best[q.Root] = prior // Count even a single leg as an opportunity.
		if i == 0 || !auditMarket(q) || !auditMarket(chain[i-1]) {
			continue
		}
		near, far := chain[i-1].leg, q.leg
		if q.Right == "P" {
			near, far = far, near
		}
		width, err := near.width(far.Contract, spot)
		debit := near.Ask.Sub(far.Bid)
		if err != nil || near.Bid.Cmp(far.Ask) <= 0 || debit.Cmp(width) >= 0 {
			continue
		}
		if prior.width.IsZero() || width.Cmp(prior.width) < 0 || width == prior.width && debit.Cmp(prior.debit) < 0 {
			best[q.Root] = matchedPair{near, far, width, debit, calendar[next-1].Truncate(24 * time.Hour)}
		}
	}
	return best, nil
}

func (m *VerticalMetrics) busy(at time.Time) bool {
	return m.Open != 0 || len(m.Rolls) > 0 && m.Rolls[len(m.Rolls)-1].Close.Equal(at)
}

func verticalDrag(long, short leg) money.Decimal {
	return long.Ask.Sub(long.Bid).Add(short.Ask.Sub(short.Bid)).Mul(money.Int(50))
}

func (a *verticalAccount) enter(i int, p matchedPair, at time.Time, fee, capUSD money.Decimal) {
	m := a.rows[i]
	m.Opportunities++
	if p.width.IsZero() {
		return
	}
	m.Available++
	long, short := p.near, p.far
	if a.credit {
		long, short = short, long
	}
	width := p.width.Mul(money.Int(100))
	cost := long.Ask.Sub(short.Bid).Mul(money.Int(100)) // negative for credit
	fees := fee.Mul(money.Int(2))
	reserve := cost.Add(fees).Add(fees)
	loss := reserve
	if a.credit {
		reserve = width.Add(fees).Add(fees)
		loss = reserve.Add(cost)
	}
	if reserve.Cmp(a.free) > 0 || a.reserved.Add(reserve).Cmp(capUSD) > 0 {
		m.Skipped++
		return
	}
	a.free, a.reserved = a.free.Sub(reserve), a.reserved.Add(reserve)
	m.Collateral, m.MaxLoss, m.Open = reserve, loss, 1
	m.Fees, m.Realized = m.Fees.Add(fees), m.Realized.Sub(fees)
	m.Unrealized = long.Bid.Sub(short.Ask).Mul(money.Int(100)).Sub(cost)
	m.Drag = m.Drag.Add(verticalDrag(long, short))
	m.Rolls = append(m.Rolls, VerticalRoll{BenchRoll: BenchRoll{
		Root: long.Root, Long: long.OCC, Short: short.OCC, Entry: at, EntryDTE: gateDTE(long.Expiry, at),
		EntryAsk: long.Ask, EntryBid: short.Bid, Deadline: p.deadline.Format(time.DateOnly)},
		Width: width, Collateral: reserve, MaxLoss: loss})
}

func (a *verticalAccount) observe(i int, at time.Time, quotes map[string]leg, fee money.Decimal, closeDTE int) bool {
	m := a.rows[i]
	if m.Open == 0 {
		return true
	}
	r := &m.Rolls[len(m.Rolls)-1]
	long, okLong := quotes[r.Long]
	short, okShort := quotes[r.Short]
	if !okLong || !okShort {
		return false
	}
	proceeds := long.Bid.Sub(short.Ask).Mul(money.Int(100))
	// Wide marks can exceed the loss bound, never the best payoff.
	if a.credit && proceeds.Sign() > 0 || !a.credit && proceeds.Cmp(r.Width) > 0 {
		return false
	}
	cost := r.EntryAsk.Sub(r.EntryBid).Mul(money.Int(100))
	m.Unrealized = proceeds.Sub(cost)
	day := at.Format(time.DateOnly)
	if day < r.Deadline {
		return true
	}
	dte := gateDTE(long.Expiry, at)
	m.Due++
	// Never clamp a wide natural crossing to the payoff bound or
	// release collateral using a price outside the funded interval.
	if day != r.Deadline || dte < closeDTE || a.credit && proceeds.Abs().Cmp(r.Width) > 0 ||
		!a.credit && proceeds.Sign() < 0 {
		return false
	}
	fees := fee.Mul(money.Int(2))
	net := m.Unrealized.Sub(fees).Sub(fees)
	if net.Add(m.MaxLoss).Sign() < 0 {
		return false
	}
	a.free, a.reserved = a.free.Add(m.Collateral).Add(net), a.reserved.Sub(m.Collateral)
	m.Fees, m.Realized = m.Fees.Add(fees), m.Realized.Add(m.Unrealized).Sub(fees)
	m.Drag = m.Drag.Add(verticalDrag(long, short))
	m.Unrealized, m.Collateral, m.MaxLoss = money.Decimal{}, money.Decimal{}, money.Decimal{}
	m.Open = 0
	m.Closed++
	r.Close, r.CloseDTE, r.ExitBid, r.ExitAsk = &at, &dte, &long.Bid, &short.Ask
	return true
}

// Aggregate session equity before measuring drawdown and peak collateral.
// Per-root drawdown uses that root's P&L contribution against starting cash.
func (a *verticalAccount) reconcile(cash, capUSD, fee money.Decimal, locks StressLocks) bool {
	t := a.total
	*t = VerticalMetrics{Peak: t.Peak, MaxDD: t.MaxDD}
	for _, m := range a.rows {
		if len(m.Rolls) != m.Open+m.Closed || m.Due != m.Closed ||
			m.Fees != fee.Mul(money.Int(int64(4*m.Closed+2*m.Open))) {
			return false
		}
		t.Open += m.Open
		t.Closed += m.Closed
		t.Due += m.Due
		t.Skipped += m.Skipped
		t.Opportunities += m.Opportunities
		t.Available += m.Available
		t.Collateral = t.Collateral.Add(m.Collateral)
		t.MaxLoss = t.MaxLoss.Add(m.MaxLoss)
		t.Fees = t.Fees.Add(m.Fees)
		t.Drag = t.Drag.Add(m.Drag)
		t.Realized = t.Realized.Add(m.Realized)
		t.Unrealized = t.Unrealized.Add(m.Unrealized)
		a.summarize(m, cash, locks)
	}
	a.summarize(t, cash, locks)
	settled := t.Realized.Add(fee.Mul(money.Int(int64(2 * t.Open))))
	return a.free.Sign() >= 0 && a.reserved == t.Collateral && t.MaxLoss.Sign() >= 0 &&
		t.MaxLoss.Cmp(a.reserved) <= 0 && a.reserved.Cmp(capUSD) <= 0 &&
		a.free.Add(a.reserved) == cash.Add(settled)
}

func (a *verticalAccount) summarize(m *VerticalMetrics, cash money.Decimal, locks StressLocks) {
	m.StressLocks = locks
	m.Availability = survivalRatio(m.Available, m.Opportunities)
	m.Compliance = survivalRatio(m.Closed, m.Due)
	m.Net = m.Realized.Add(m.Unrealized)
	if m.Collateral.Cmp(m.Peak) > 0 {
		m.Peak = m.Collateral
	}
	if !m.Peak.IsZero() {
		efficiency := m.Net.Quo(m.Peak)
		m.Efficiency = &efficiency
	}
	equity := cash.Add(m.Net)
	peak, seen := a.high[m]
	if !seen {
		peak = cash
	}
	if equity.Cmp(peak) > 0 {
		peak = equity
	}
	a.high[m] = peak
	dd := peak.Sub(equity).Mul(money.Int(100)).Quo(peak)
	if dd.Cmp(m.MaxDD) > 0 {
		m.MaxDD = dd
	}
}
