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

// A single synthetic fixture binds clocks, quotes, terms and risk settings.
// String prices keep input precision independent of the JSON number decoder.
type rollFixture struct {
	StressLocks
	Synthetic    bool              `json:"synthetic"`
	Cash         string            `json:"initial_cash_usd"`
	Spots        map[string]string `json:"spots"`
	Terms        json.RawMessage   `json:"contract_terms"`
	Observations []rollObservation `json:"observations"`
}

type rollObservation struct {
	At     string       `json:"at"`
	Quotes []chainQuote `json:"quotes"`
}

type RollBenchReport struct {
	StressLocks
	Schema      string           `json:"schema"`
	Synthetic   bool             `json:"synthetic"`
	Evidence    string           `json:"evidence"`
	InputSHA256 string           `json:"input_sha256"`
	Cash        money.Decimal    `json:"initial_cash_usd"`
	RiskCap     money.Decimal    `json:"risk_cap_usd"`
	Fee         money.Decimal    `json:"fee_per_leg_contract"`
	Sessions    int              `json:"session_count"`
	Grid        [9]RollBenchCell `json:"grid"`
}

type RollBenchCell struct {
	StressLocks
	MinDTE        int            `json:"entry_dte_min"`
	MaxDTE        int            `json:"entry_dte_max"`
	CloseDTE      int            `json:"close_dte"`
	Opportunities int            `json:"in_band_root_sessions"`
	Available     int            `json:"quoted_vertical_root_sessions"`
	Availability  *money.Decimal `json:"fill_availability_ratio"`
	Skipped       int            `json:"skipped_budget_count"`
	Due           int            `json:"scheduled_closes_due"`
	Closed        int            `json:"on_time_closes"`
	Compliance    *money.Decimal `json:"forced_close_compliance"`
	Open          int            `json:"open_count"`
	OpenRisk      money.Decimal  `json:"open_risk_usd"`
	Fees          money.Decimal  `json:"fees_usd"`
	Drag          money.Decimal  `json:"natural_crossing_drag_usd"`
	Realized      money.Decimal  `json:"realized_pnl_usd"`
	Unrealized    money.Decimal  `json:"unrealized_pnl_usd"`
	Net           money.Decimal  `json:"net_pnl_usd"`
	Equity        money.Decimal  `json:"final_equity_usd"`
	MaxDD         money.Decimal  `json:"max_drawdown_pct"`
	Rolls         []BenchRoll    `json:"rolls"`
}

// These are simulated crossings, never broker executions. A tape ending
// before a deadline leaves the original spread open and exit fields null.
type BenchRoll struct {
	Root     string         `json:"root"`
	Long     string         `json:"long"`
	Short    string         `json:"short"`
	Entry    time.Time      `json:"entry_at"`
	EntryDTE int            `json:"entry_dte"`
	EntryAsk money.Decimal  `json:"long_ask"`
	EntryBid money.Decimal  `json:"short_bid"`
	Deadline string         `json:"scheduled_close_date"`
	Close    *time.Time     `json:"close_at"`
	CloseDTE *int           `json:"actual_close_dte"`
	ExitBid  *money.Decimal `json:"long_bid"`
	ExitAsk  *money.Decimal `json:"short_ask"`
}

type benchRun struct {
	cell   *RollBenchCell
	ledger ForwardLedger
	peak   money.Decimal
	held   map[string]*forwardSpread
	index  map[string]int
}

// ReplayRollBench compares nine independent accounts over the same clocks.
// Reject the entire result on incomplete evidence, even after earlier closes.
func ReplayRollBench(raw []byte) (RollBenchReport, error) {
	var f rollFixture
	var wire gateWire
	locks := StressLocks{"NOT_QUALIFIED", "ROUTE_SHADOW_ONLY", true, "2500.00", "0.00"}
	if wire.decode(raw, &f) != nil || wire.incomplete || wire.breach || f.StressLocks != locks || !f.Synthetic ||
		len(f.Spots) == 0 || len(f.Spots) > 3 || len(f.Observations) < 2 || len(f.Observations) > 256 {
		return RollBenchReport{}, errFixture
	}
	cash, err := money.Parse(f.Cash)
	if err != nil || !snapshotPrice.MatchString(f.Cash) || cash.Sign() <= 0 {
		return RollBenchReport{}, errFixture
	}
	spots := make(map[string]money.Decimal)
	for root, s := range f.Spots {
		price, err := money.Parse(s)
		if err != nil || !snapshotPrice.MatchString(s) || price.Sign() <= 0 {
			return RollBenchReport{}, errFixture
		}
		spots[root] = price
	}
	terms, err := ParseContractTerms(f.Terms)
	if err != nil {
		return RollBenchReport{}, errFixture
	}
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		return RollBenchReport{}, errFixture
	}
	records := make([]Snapshot, len(f.Observations))
	for i, o := range f.Observations {
		at, err := time.Parse(time.RFC3339Nano, o.At)
		if err != nil || at.UTC().Format(time.RFC3339Nano) != o.At || !benchHours(at.In(ny)) {
			return RollBenchReport{}, errFixture
		}
		data, err := json.Marshal(chainRecord{Date: at.Format(time.DateOnly), Feed: "indicative", Quotes: o.Quotes})
		if err != nil {
			return RollBenchReport{}, errFixture
		}
		records[i] = Snapshot{Name: fmt.Sprintf("%x.json", sha256.Sum256(data)), Data: data, At: at}
	}
	if !ConsecutiveSnapshotSessions(records) {
		return RollBenchReport{}, errFixture
	}
	calendar, err := etfshadow.Sessions(time.Date(2027, 12, 31, 23, 59, 59, 0, time.UTC))
	if err != nil {
		return RollBenchReport{}, errFixture
	}
	r := RollBenchReport{StressLocks: locks, Schema: "gelt.options.roll_bench.v1", Synthetic: true,
		Evidence: "INDICATIVE_QUOTE_AVAILABILITY_ONLY", InputSHA256: fmt.Sprintf("%x", sha256.Sum256(raw)),
		Cash: cash, RiskCap: money.Int(250), Fee: money.MustParse("0.655"), Sessions: len(records)}
	if cash.Cmp(r.RiskCap) < 0 {
		r.RiskCap = cash
	}
	var runs [9]benchRun
	bands := [...][2]int{{14, 21}, {21, 35}, {30, 45}}
	for i, band := range bands {
		for j, closeDTE := range [...]int{2, 5, 7} {
			k := 3*i + j
			r.Grid[k] = RollBenchCell{StressLocks: locks, MinDTE: band[0], MaxDTE: band[1], CloseDTE: closeDTE, Rolls: []BenchRoll{}}
			runs[k] = benchRun{cell: &r.Grid[k], peak: cash, held: make(map[string]*forwardSpread), index: make(map[string]int),
				ledger: ForwardLedger{InitialCash: cash, Cash: cash, Fee: r.Fee, CloseDTE: closeDTE}}
		}
	}
	roots := slices.Sorted(maps.Keys(spots))
	for _, s := range records {
		chain, err := auditChain(s)
		if err != nil {
			return RollBenchReport{}, errFixture
		}
		quotes := make(map[string]leg, len(chain))
		for _, q := range chain {
			if !terms.standard[q.OCC] {
				return RollBenchReport{}, errFixture
			}
			if auditMarket(q) {
				quotes[q.OCC] = q.leg
			}
		}
		for i, band := range bands {
			choices := benchEntries(chain, spots, s.At, band)
			for j := range 3 {
				run := &runs[3*i+j]
				if !run.settle(s.At, roots, quotes) || !run.enter(s.At, roots, choices, quotes, r.RiskCap, calendar) || !run.mark(r.RiskCap) {
					return RollBenchReport{}, errFixture
				}
			}
		}
	}
	for i := range r.Grid {
		c := &r.Grid[i]
		c.Availability = survivalRatio(c.Available, c.Opportunities)
		c.Compliance = survivalRatio(c.Closed, c.Due)
	}
	return r, nil
}

// ConsecutiveSnapshotSessions checks dates. Check New York wall time
// separately, including every short session in NYSE-2025-2027-v1.
func benchHours(local time.Time) bool {
	closeHour := 16
	switch local.Format(time.DateOnly) {
	case "2025-07-03", "2025-11-28", "2025-12-24", "2026-11-27", "2026-12-24", "2027-11-26":
		closeHour = 13
	}
	y, m, d := local.Date()
	return !local.Before(time.Date(y, m, d, 9, 30, 0, 0, local.Location())) &&
		!local.After(time.Date(y, m, d, closeHour, 0, 0, 0, local.Location()))
}

type benchPair struct {
	long, short leg
	debit       money.Decimal
}

// Presence in the map means at least one in-band contract was observed.
// Never remove a stale strike before comparing adjacent quotes.
func benchEntries(chain []entryLeg, spots map[string]money.Decimal, at time.Time, band [2]int) map[string]benchPair {
	best := make(map[string]benchPair)
	for i, q := range chain {
		dte := gateDTE(q.Expiry, at)
		spot, requested := spots[q.Root]
		if !requested || dte < band[0] || dte > band[1] {
			continue
		}
		prior, seen := best[q.Root]
		if !seen {
			best[q.Root] = benchPair{} // Record the opportunity even without a usable pair.
		}
		if i == 0 || !auditMarket(q) || !auditMarket(chain[i-1]) {
			continue
		}
		long, short := chain[i-1].leg, q.leg
		if q.Right == "P" {
			long, short = short, long
		}
		width, err := long.width(short.Contract, spot)
		price := long.Ask.Sub(short.Bid)
		if err != nil || price.Sign() <= 0 || price.Cmp(width) >= 0 {
			continue
		}
		debit := price.Mul(money.Int(100))
		if prior.debit.IsZero() || debit.Cmp(prior.debit) < 0 {
			best[q.Root] = benchPair{long, short, debit}
		}
	}
	return best
}

// Settle positive proceeds before debit exits. Keep closed roots out of
// entry consideration until the next session, but immediately free cash.
func (r *benchRun) settle(at time.Time, roots []string, quotes map[string]leg) bool {
	c := r.cell
	for _, debitExit := range []bool{false, true} {
		for _, root := range roots {
			p := r.held[root]
			if p == nil {
				continue
			}
			b := p.position.Book
			long, okLong := quotes[b.Long]
			short, okShort := quotes[b.Short]
			if !okLong || !okShort {
				return false
			}
			due := !at.Before(p.deadline)
			if (due && long.Bid.Cmp(short.Ask) < 0) != debitExit {
				continue
			}
			e := r.ledger.event(p, quotes, nil, at, false)
			if e.Action == "UNRESOLVED_HOLD" {
				return false
			}
			if !due {
				continue
			}
			c.Due++
			if e.Action != "CLOSE" || at.Truncate(24*time.Hour) != p.deadline {
				return false
			}
			roll := &c.Rolls[r.index[root]]
			roll.Close, roll.CloseDTE, roll.ExitBid, roll.ExitAsk = &at, &e.DTE, e.LongPrice, e.ShortPrice
			c.Closed++
			c.Drag = c.Drag.Add(e.Drag)
			r.ledger.Fees = r.ledger.Fees.Add(p.position.Book.Fees)
			r.ledger.Realized = r.ledger.Realized.Add(p.position.Book.Realized)
			c.OpenRisk = c.OpenRisk.Sub(p.position.Allocated)
			delete(r.held, root)
		}
	}
	return true
}

func (r *benchRun) enter(at time.Time, roots []string, choices map[string]benchPair, quotes map[string]leg, limit money.Decimal, calendar []time.Time) bool {
	c := r.cell
	fees := r.ledger.Fee.Mul(money.Int(2))
	for _, root := range roots {
		pair, observed := choices[root]
		last, seen := r.index[root]
		if !observed || r.held[root] != nil || seen && c.Rolls[last].Close.Equal(at) {
			continue
		}
		c.Opportunities++
		if pair.debit.IsZero() {
			continue
		}
		c.Available++
		stake := pair.debit.Add(fees).Add(fees)
		if stake.Cmp(r.ledger.Cash) > 0 || stake.Add(c.OpenRisk).Cmp(limit) > 0 {
			c.Skipped++
			continue
		}
		target := pair.long.Expiry.AddDate(0, 0, -c.CloseDTE)
		next, _ := slices.BinarySearchFunc(calendar, target.AddDate(0, 0, 1), time.Time.Compare)
		if next == 0 || target.After(calendar[len(calendar)-1]) {
			return false
		}
		deadline := calendar[next-1].Truncate(24 * time.Hour)
		if !deadline.After(at) {
			return false
		}
		b := Book{Long: pair.long.OCC, Short: pair.short.OCC, Remaining: 1, Debit: pair.debit, Basis: pair.debit,
			MaxLoss: pair.debit, Fees: fees, Cash: fees, Realized: money.Int(0).Sub(fees)}
		if r.ledger.markOrClose(&b, pair.long, pair.short, false) != "" {
			return false
		}
		p := &forwardSpread{position: PortfolioPosition{Root: root, Allocated: stake, Book: b}, expiry: pair.long.Expiry, deadline: deadline}
		e := r.ledger.event(p, quotes, nil, at, true)
		r.ledger.Cash = r.ledger.Cash.Sub(stake)
		c.OpenRisk = c.OpenRisk.Add(stake)
		c.Drag = c.Drag.Add(e.Drag)
		r.held[root] = p
		r.index[root] = len(c.Rolls)
		c.Rolls = append(c.Rolls, BenchRoll{Root: root, Long: b.Long, Short: b.Short, Entry: at, EntryDTE: e.DTE,
			EntryAsk: *e.LongPrice, EntryBid: *e.ShortPrice, Deadline: deadline.Format(time.DateOnly)})
	}
	return true
}

func (r *benchRun) mark(limit money.Decimal) bool {
	c := r.cell
	// Reconcile a copy. The persistent ledger carries free cash and
	// settled totals only, so marks never charge fees or crossing twice.
	mark := r.ledger
	if !mark.reconcile(slices.Collect(maps.Values(r.held))) || mark.Equity == nil || mark.OpenRisk != c.OpenRisk ||
		mark.Open+c.Closed != len(c.Rolls) || c.OpenRisk.Cmp(limit) > 0 {
		return false
	}
	c.Open, c.Fees = mark.Open, mark.Fees
	c.Realized, c.Unrealized = mark.Realized, *mark.Unrealized
	c.Equity = *mark.Equity
	c.Net = c.Equity.Sub(mark.InitialCash)
	if c.Equity.Cmp(r.peak) > 0 {
		r.peak = c.Equity
	}
	dd := r.peak.Sub(c.Equity).Mul(money.Int(100)).Quo(r.peak)
	if dd.Cmp(c.MaxDD) > 0 {
		c.MaxDD = dd
	}
	return true
}
