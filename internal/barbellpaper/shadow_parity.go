package barbellpaper

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"gelt/internal/barbell500"
	"gelt/internal/etfshadow"
	"gelt/internal/money"
)

// The fixture selects built-in synthetic histories. It cannot supply
// outcomes, prices from a data lake, credentials, or a journal path.
type parityFixture struct {
	Schema string `json:"schema"`
	Locked bool   `json:"tier3_locked"`
	Suite  string `json:"suite"`
	Lookup string `json:"mock_lookup_prefix,omitempty"`
	Submit string `json:"mock_submit,omitempty"`
}

type ParityReport struct {
	Schema      string      `json:"schema"`
	Status      string      `json:"status"`
	Locked      bool        `json:"tier3_locked"`
	Route       string      `json:"route"`
	Synthetic   bool        `json:"synthetic"`
	Floor       string      `json:"owner_btc_floor"`
	Suite       string      `json:"suite"`
	Verdict     string      `json:"verdict"`
	FloorChecks []string    `json:"paper_boundary_checks,omitempty"`
	Rows        []parityRow `json:"observations"`
}

type parityRow struct {
	Sequence       string    `json:"sequence"`
	Bar            time.Time `json:"as_of"`
	At             time.Time `json:"paper_at"`
	ETF            string    `json:"etf_cap"`
	Crypto         string    `json:"crypto_cap"`
	ShadowHoldings [2]string `json:"shadow_holdings"`
	PaperHoldings  [2]string `json:"paper_holdings"`
	ShadowEquity   string    `json:"shadow_equity"`
	PaperEquity    string    `json:"paper_equity"`
	Difference     string    `json:"paper_minus_shadow_usd"`
	ShadowBreaker  bool      `json:"shadow_breaker"`
	PaperBreaker   bool      `json:"paper_breaker"`
	PaperCash      string    `json:"paper_cash"`
	PaperFees      string    `json:"paper_fees"`
	TotalBTC       string    `json:"total_btc"`
	AvailableBTC   string    `json:"available_btc"`
	Actions        []string  `json:"actions"`
	Fills          int       `json:"fills"`
	Drift          []string  `json:"drift"`
}

var errParity = errors.New("invalid synthetic parity evidence")
var errParityDrift = errors.New("exact shadow and Paper results differ")

// Equity is compared before the receipt's two-place display rounding.
// The planner consumes the actual shadow decision. Only an emitted
// intent has a Paper target, so a missing intent cannot prove a cap.
func parityReceipt(e barbell500.ForwardETF, c barbell500.Tape, s barbell500.Forward) forward {
	return forward{Schema: "gelt.barbell.forward.v1", CryptoSHA: fingerprint(c), ETFSHA: fingerprint(e), Strategy: cappedCore, Mode: "invvol",
		State: s.State, AsOf: s.AsOf, Locked: e.Tier3Locked && c.Tier3Locked, Route: e.Route, Status: "NOT_QUALIFIED", Equity: s.Equity.Fixed(2),
		Reserve: s.Reserve.Fixed(2), ETF: s.ETFCap.Fixed(2), Crypto: s.CryptoCap.Fixed(2), MaxDD: s.MaxDDPct.Fixed(6),
		Trips: s.BreakerTrips, ETFHeld: s.ETFHeld, CryptoHeld: s.CryptoHeld, Bars: s.BarsProcessed, ETFBars: s.ETFBarsProcessed,
		CryptoFirst: s.CryptoFirstDate, ETFFirst: s.ETFFirstDate}
}

type parityMarket struct {
	etf    barbell500.ForwardETF
	crypto barbell500.Tape
	prices map[string]money.Decimal
}

// Monday through Friday opens. All earlier observations are flat
// except the Friday ETF signal and Sunday crypto breakout. Trim BOTH
// calendars at the observation boundary before calling the engine.
func parityHistory(sequence string, day int) (parityMarket, error) {
	var m parityMarket
	first := time.Date(2025, 7, 14, 0, 0, 0, 0, time.UTC)
	end := first.AddDate(0, 0, day+1)
	dates, err := sessions(end)
	if err != nil || len(dates) < 122+day {
		return m, errParity
	}
	m.etf = barbell500.ForwardETF{Sessions: dates, AsOf: end, Tier3Locked: true, Route: barbell500.Route, Bars: map[string][]barbell500.ForwardBar{}}
	m.prices = map[string]money.Decimal{}
	for _, symbol := range etfshadow.Symbols() {
		for i, date := range dates {
			n := i - (len(dates) - 1 - day)
			open, closePrice := int64(100), int64(100)
			switch sequence {
			case "reweight":
				if symbol == "GLD" && n == -1 || symbol == "TLT" && n == 1 {
					closePrice = 110
				}
				if symbol == "GLD" && n == 1 {
					open = 125
				}
			case "rotation", "reserve":
				if symbol == "GLD" && (n == -1 || n == 0) || symbol == "TLT" && (n == 1 || n == 2) {
					closePrice = 110
				}
			case "breaker":
				if symbol == "GLD" {
					open = 225
					if n == 2 {
						open = 150
					}
					if n >= -1 {
						closePrice = 110
					}
				}
			}
			m.prices[symbol] = money.Int(open)
			m.etf.Bars[symbol] = append(m.etf.Bars[symbol], barbell500.ForwardBar{At: date, Open: money.Int(open), Close: money.Int(closePrice)})
		}
	}
	m.crypto = barbell500.Tape{Source: "synthetic", Tier3Locked: true, Route: barbell500.Route, Bars: map[string][][]string{}}
	for n := -56; n <= day; n++ {
		m.crypto.Sessions = append(m.crypto.Sessions, first.AddDate(0, 0, n).Unix())
		for _, symbol := range []string{"BTC/USD", "ETH/USD"} {
			open, closePrice := "100", "100"
			if sequence == "reweight" && symbol == "BTC/USD" && n == 1 {
				closePrice = "105"
			}
			if sequence == "crypto" || sequence == "dust" || sequence == "reserve" {
				if symbol == "BTC/USD" {
					switch n {
					case -1:
						closePrice = "105"
					case 0:
						closePrice = "99"
					case 1:
						closePrice = "107"
					}
					if sequence == "dust" {
						switch n {
						case 0:
							closePrice = "106"
						case 1:
							closePrice = "99"
						case 2:
							open = "4"
						}
					}
				} else if n == 1 {
					closePrice = "110"
				}
			}
			m.prices[symbol] = money.MustParse(open)
			m.crypto.Bars[symbol] = append(m.crypto.Bars[symbol], []string{open, closePrice})
		}
	}
	return m, nil
}

// A scenario owns its private journal and carries only actual published
// budgets into subsequent plans. No caller-supplied directory is writable.
type parityBook struct {
	fixture parityFixture
	root    *os.Root
	account accountFixture
	serial  int
	fees    money.Decimal
}

func newParityBook(root *os.Root, fixture parityFixture) (*parityBook, error) {
	a := accountFixture{snapshot: snapshot{Equity: "500.00", Cash: "500.00", Positions: []position{{"BTC/USD", OwnerBTCFloor, OwnerBTCFloor, "100.000000000"}}},
		Budget: &SleeveBudget{InitialUSD: "500.00", RealizedPnLUSD: "0.00", FeesPaidUSD: "0.00", Positions: []SleevePosition{}}}
	if err := root.WriteFile(budgetFile, publicationJSON(a.Budget), 0600); err != nil {
		return nil, errParity
	}
	return &parityBook{fixture: fixture, root: root, account: a}, nil
}

// The counterparty fills at the synthetic open. Compute its post snapshot
// from the actual order terms, independently of the publisher's ledger.
func (b *parityBook) fill(after *snapshot, o Order, price money.Decimal) (reply, error) {
	var qty money.Decimal
	var ok bool
	if price.Sign() <= 0 {
		return reply{}, errParity
	}
	if o.Side == "buy" && o.Notional != nil {
		qty, ok = decimal(o.Notional.String())
		qty = qty.Quo(price)
	} else if o.Side == "sell" && o.Qty != nil {
		qty, ok = decimal(o.Qty.String())
	} else {
		return reply{}, errParity
	}
	if !ok || qty.Sign() <= 0 || floor(qty, 9) != qty {
		return reply{}, errParity
	}
	fee := money.Int(0)
	if isCrypto(o.Symbol) {
		fee = money.Int(25)
	}
	net := money.Int(1).Sub(fee.Quo(money.Int(10000)))
	i := slices.IndexFunc(after.Positions, func(p position) bool { return p.Symbol == o.Symbol })
	if i < 0 {
		i = len(after.Positions)
		after.Positions = append(after.Positions, position{o.Symbol, "0.000000000", "0.000000000", price.Fixed(9)})
	}
	p := &after.Positions[i]
	q, valid := positionAmount(p.Qty)
	cash, free := cashBalance(after.Cash)
	if !valid || !free {
		return reply{}, errParity
	}
	value := qty.Mul(price)
	b.fees = b.fees.Add(value.Mul(fee).Quo(money.Int(10000)))
	if o.Side == "buy" {
		q, cash = q.Add(qty.Mul(net)), cash.Sub(value)
	} else {
		q, cash = q.Sub(qty), cash.Add(value.Mul(net))
	}
	if q.Sign() < 0 || o.Symbol == "BTC/USD" && q.Cmp(owner) < 0 || cash.Cmp(money.Int(50)) < 0 || q != floor(q, 9) {
		return reply{}, errParity
	}
	p.Qty, p.Available = q.Fixed(9), q.Fixed(9)
	after.Cash = dollars(cash)
	b.serial++
	a := observation{acknowledgement{o.ID, o.Symbol, o.Side, "filled"}, fmt.Sprintf("11111111-2222-3333-4444-%012d", b.serial), qty.String(), price.String(), fee.String(), false}
	return reply{URL: b.fixture.Lookup + o.ID, Code: 200, Body: publicationJSON(a)}, nil
}

// Re-mark the counterparty inventory without counting the owner's BTC.
func parityMark(s snapshot) (money.Decimal, [2]string, error) {
	var held [2]string
	v, ok := cashBalance(s.Cash)
	if !ok || v.Cmp(money.Int(50)) < 0 || OwnerBTCFloor != "0.000207247" {
		return v, held, errParity
	}
	found := false
	for _, p := range s.Positions {
		q, valid := positionAmount(p.Qty)
		free, available := positionAmount(p.Available)
		price, priced := amount(p.Price, 9)
		if !valid || !available || !priced || free != q || price.Sign() <= 0 {
			return v, held, errParity
		}
		if p.Symbol == "BTC/USD" {
			if found || q.Cmp(owner) < 0 || free.Cmp(owner) < 0 {
				return v, held, errParity
			}
			found = true
			q = q.Sub(owner)
		}
		if q.IsZero() {
			continue
		}
		i := 0
		if isCrypto(p.Symbol) {
			i = 1
		}
		if held[i] != "" {
			return v, held, errParity
		}
		held[i] = p.Symbol
		v = v.Add(q.Mul(price))
	}
	if !found {
		return v, held, errParity
	}
	return v, held, nil
}

func (b *parityBook) execute(ctx context.Context, day int, f forward, prices map[string]money.Decimal, s barbell500.Forward, row *parityRow) (*SleeveBalances, error) {
	a := b.account
	a.At = row.At
	for i, p := range a.Positions {
		a.Positions[i].Price = prices[p.Symbol].Fixed(9)
	}
	value, _, err := parityMark(a.snapshot)
	if err != nil {
		return nil, err
	}
	a.Equity = value.Fixed(2)
	latch, err := loadLatch(b.root)
	if err != nil {
		return nil, errParity
	}
	// A halted receipt forces a breaker. Probe the same account and
	// actual journal latch against the flat control's active receipt
	// so that the receipt cannot mask a missed Paper trip or recovery.
	preview, err := planAccount(f, a.snapshot, !latch.At.IsZero(), nil, a.Budget)
	if err != nil || !preview.Locked || preview.Sleeve == nil || preview.Origin != origin || preview.Sleeve.VirtualEquity != dollars(value) {
		return nil, errParity
	}
	probe := preview
	if f.State == "breaker_halted" {
		control, err := parityHistory("cash", day)
		if err != nil {
			return nil, err
		}
		flat, err := barbell500.SimulateForwardCappedCore(control.etf, control.crypto, true)
		if err != nil || flat.State != "active" || flat.AsOf != f.AsOf {
			return nil, errParity
		}
		probe, err = planAccount(parityReceipt(control.etf, control.crypto, flat), a.snapshot, !latch.At.IsZero(), nil, a.Budget)
		if err != nil {
			return nil, errParity
		}
	}
	if probe.Breaker != (!latch.At.IsZero() || value.Cmp(money.Int(425)) <= 0) {
		return nil, errParity
	}
	after := a.snapshot
	after.At = a.At.Add(time.Minute)
	after.Positions = slices.Clone(a.Positions)
	placements, terminal := script{}, script{}
	for _, intent := range preview.Intents {
		want := money.Int(0)
		if !row.ShadowBreaker && intent.Symbol == s.ETFHeld {
			want = s.ETFCap
		}
		if !row.ShadowBreaker && intent.Symbol == s.CryptoHeld {
			want = s.CryptoCap
		}
		target, valid := decimal(intent.Target.String())
		if !valid {
			return nil, errParity
		}
		if want != target {
			row.Drift = append(row.Drift, "target:"+intent.Symbol)
		}
		action := intent.Symbol + "@" + intent.Target.String() + ":"
		if intent.Order == nil {
			row.Actions = append(row.Actions, action+intent.Deferred)
			continue
		}
		o := *intent.Order
		row.Actions = append(row.Actions, action+o.Side)
		r, err := b.fill(&after, o, prices[o.Symbol])
		if err != nil {
			return nil, err
		}
		// All lookups and submissions are consumed by script.RoundTrip.
		placements = append(placements, reply{URL: r.URL, Code: 404, Body: json.RawMessage(`{"code":40410000,"message":"order not found"}`)},
			reply{URL: b.fixture.Submit, Code: 200, Body: publicationJSON(acknowledgement{o.ID, o.Symbol, o.Side, "new"})})
		terminal = append(terminal, r)
	}
	var out bytes.Buffer
	var got struct {
		Plan Plan `json:"plan"`
	}
	if Simulate(ctx, publicationJSON(f), publicationJSON(a), publicationJSON(placements), b.root.Name(), &out) != nil ||
		json.Unmarshal(out.Bytes(), &got) != nil || !bytes.Equal(publicationJSON(preview), publicationJSON(got.Plan)) {
		return nil, errParity
	}
	if probe.Breaker != row.ShadowBreaker {
		row.Drift = append(row.Drift, "opening_breaker")
	}
	row.PaperBreaker = got.Plan.Breaker
	b.account = a
	if len(terminal) == 0 {
		return got.Plan.Sleeve, nil
	}
	value, _, err = parityMark(after)
	if err != nil {
		return nil, err
	}
	after.Equity = value.Fixed(2)
	if replace(b.root, "terminal.json", publicationJSON(terminal)) != nil || replace(b.root, "post.json", publicationJSON(after)) != nil {
		return nil, errParity
	}
	pub, err := PublishFills(ctx, b.root)
	if err != nil || !pub.Locked || pub.SleeveBalances == nil || pub.Fills != len(terminal) || pub.Orders != len(terminal) {
		return nil, errParity
	}
	raw, err := publicationFile(b.root, budgetFile)
	var saved publishedBudget
	if err != nil || !canonical(raw, &saved) || saved.Cash != pub.VirtualCash || saved.Equity != pub.VirtualEquity {
		return nil, errParity
	}
	b.account = accountFixture{after, &saved.SleeveBudget}
	row.Fills, row.PaperBreaker = pub.Fills, pub.Breaker
	return pub.SleeveBalances, nil
}

func (b *parityBook) step(ctx context.Context, sequence string, day int) (parityRow, error) {
	m, err := parityHistory(sequence, day)
	if err != nil {
		return parityRow{}, err
	}
	// Paper can only consume the last completed receipt. Use the next
	// session's open for its marks and fills. The same-session shadow
	// replay is a benchmark only and never supplied to the planner.
	prior, err := barbell500.SimulateForwardCappedCore(m.etf, m.crypto, true)
	if err != nil {
		return parityRow{}, errParity
	}
	f := parityReceipt(m.etf, m.crypto, prior)
	today, err := parityHistory(sequence, day+1)
	if err != nil || today.etf.Sessions[len(today.etf.Sessions)-1].Truncate(24*time.Hour) != f.AsOf {
		return parityRow{}, errParity
	}
	s, err := barbell500.SimulateForwardCappedCore(today.etf, today.crypto, true)
	if err != nil || s.AsOf != f.AsOf.AddDate(0, 0, 1) || s.Reserve != money.Int(50) || s.State == "warmup" || s.ETFCap.Cmp(money.Int(225)) > 0 ||
		s.ETFCap.Add(s.CryptoCap).Cmp(money.Int(450)) > 0 {
		return parityRow{}, errParity
	}
	row := parityRow{Sequence: sequence, Bar: f.AsOf, At: f.AsOf.Add(13*time.Hour + 30*time.Minute), ETF: s.ETFCap.String(), Crypto: s.CryptoCap.String(),
		ShadowHoldings: [2]string{s.ETFHeld, s.CryptoHeld}, ShadowEquity: s.Equity.String(), ShadowBreaker: s.BreakerTrips == 1,
		Actions: []string{}, Drift: []string{}}
	if sequence == "breaker" && day == 1 {
		row.At = f.AsOf.Add(21 * time.Hour)
	}
	balances, err := b.execute(ctx, day, f, today.prices, s, &row)
	if err != nil {
		return parityRow{}, err
	}
	v, held, err := parityMark(b.account.snapshot)
	btc, btcErr := btcBalance(b.account.snapshot)
	if err != nil || btcErr != nil || balances.VirtualCash != b.account.Cash || balances.VirtualEquity != dollars(v) ||
		balances.FeesPaidUSD != b.account.Budget.FeesPaidUSD || balances.FeesPaidUSD != dollars(b.fees) {
		return parityRow{}, errParity
	}
	// Do not let a receipt-triggered breaker substitute for the actual
	// off-hours boundary, a durable journal latch, or the next-open sale.
	if sequence == "breaker" && (day == 1 || day == 2) {
		latch, err := loadLatch(b.root)
		if err != nil || latch.At.IsZero() || !row.PaperBreaker ||
			day == 1 && (v != money.Int(425) || row.Fills != 0 || !slices.Contains(row.Actions, "GLD@0.00:NYSE_CLOSED")) ||
			day == 2 && (row.Fills != 1 || held[0] != "" || !slices.Contains(row.Actions, "GLD@0.00:sell")) {
			return parityRow{}, errParity
		}
	}
	if sequence == "reserve" && day == 0 && (row.Fills != 2 || balances.VirtualCash != "50.00") ||
		sequence == "dust" && day == 1 && (row.Fills != 0 || !slices.Contains(row.Actions, "BTC/USD@0.00:CRYPTO_MINIMUM")) {
		return parityRow{}, errParity
	}
	row.TotalBTC, row.AvailableBTC = btc.Qty, btc.Available
	row.PaperCash, row.PaperFees = balances.VirtualCash, balances.FeesPaidUSD
	row.PaperEquity, row.PaperHoldings = v.String(), held
	row.Difference = v.Sub(s.Equity).String()
	if s.Equity != v {
		row.Drift = append(row.Drift, "equity")
	}
	if row.ShadowHoldings != held {
		row.Drift = append(row.Drift, "holdings")
	}
	if row.ShadowBreaker != row.PaperBreaker {
		row.Drift = append(row.Drift, "breaker")
	}
	return row, nil
}

func runParitySequence(ctx context.Context, sequence string, fixture parityFixture) ([]parityRow, error) {
	dir, err := os.MkdirTemp("", "gelt-synthetic-parity-")
	if err != nil {
		return nil, errParity
	}
	defer func() { _ = os.RemoveAll(dir) }()
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, errParity
	}
	defer func() { _ = root.Close() }()
	b, err := newParityBook(root, fixture)
	if err != nil {
		return nil, err
	}
	var rows []parityRow
	for day := range 4 {
		row, err := b.step(ctx, sequence, day)
		if err != nil {
			return nil, fmt.Errorf("%s bar %d: %w", sequence, day+1, err)
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// These probes constrain the planner's available cash or inventory.
// They are one-sided checks, never evidence of a shadow fill.
func parityBoundaries() ([]string, error) {
	var checks []string
	for _, tc := range []struct{ sequence, symbol, below, at string }{
		{"rotation", "GLD", "99.99", "100.00"}, {"crypto", "BTC/USD", "149.99", "150.00"},
	} {
		m, err := parityHistory(tc.sequence, 0)
		if err != nil {
			return nil, err
		}
		s, err := barbell500.SimulateForwardCappedCore(m.etf, m.crypto, true)
		if err != nil {
			return nil, errParity
		}
		f := parityReceipt(m.etf, m.crypto, s)
		a := accountFixture{snapshot: snapshot{At: f.AsOf.Add(14 * time.Hour), Equity: "500.00", Positions: []position{{"BTC/USD", OwnerBTCFloor, OwnerBTCFloor, "100.000000000"}}},
			Budget: &SleeveBudget{RealizedPnLUSD: "0.00", FeesPaidUSD: "0.00", Positions: []SleevePosition{}}}
		for _, cash := range []string{tc.below, tc.at} {
			a.Cash = cash
			p, err := Reconcile(publicationJSON(f), publicationJSON(a))
			if err != nil || !p.Locked || len(p.Intents) != 1 || p.Intents[0].Symbol != tc.symbol {
				return nil, errParity
			}
			i := p.Intents[0]
			if cash == tc.below {
				if i.Order != nil || i.Deferred != "ENTRY_FLOOR" {
					return nil, errParity
				}
			} else if i.Order == nil || i.Order.Notional == nil || i.Order.Notional.String() != tc.at || i.Order.Side != "buy" {
				return nil, errParity
			}
		}
		checks = append(checks, tc.symbol+" entry "+tc.at)
	}
	m, err := parityHistory("cash", 0)
	if err != nil {
		return nil, err
	}
	s, err := barbell500.SimulateForwardCappedCore(m.etf, m.crypto, true)
	if err != nil {
		return nil, errParity
	}
	f := parityReceipt(m.etf, m.crypto, s)
	for _, tc := range []struct{ qty, free, reason string }{
		{"0.099900000", "0.099900000", "CRYPTO_MINIMUM"},
		{"0.100000000", "0.099999999", "INVENTORY_HELD"},
		{"0.100000000", "0.100000000", ""},
	} {
		total := owner.Add(money.MustParse(tc.qty))
		free := owner.Add(money.MustParse(tc.free))
		a := snapshot{At: f.AsOf.Add(14 * time.Hour), Equity: "500.00", Cash: "490.00",
			Positions: []position{{"BTC/USD", total.Fixed(9), free.Fixed(9), "100.000000000"}}}
		p, err := Reconcile(publicationJSON(f), publicationJSON(a))
		if err != nil || len(p.Intents) != 1 || p.Intents[0].Deferred != tc.reason {
			return nil, errParity
		}
		o := p.Intents[0].Order
		if tc.reason == "" {
			if o == nil || o.Side != "sell" || o.Qty == nil || o.Qty.String() != tc.qty {
				return nil, errParity
			}
		} else if o != nil {
			return nil, errParity
		}
	}
	return append(checks, "BTC/USD minimum 10.00", "BTC/USD protected total and available"), nil
}

// ShadowParity collects all discrepancies, returning an error even for
// known differences. A flat control never certifies a trading sequence.
func ShadowParity(ctx context.Context, raw []byte) (ParityReport, error) {
	var fixture parityFixture
	if !canonical(raw, &fixture) || !fixture.Locked || fixture.Schema != "gelt.synthetic.barbell_paper_parity.v1" ||
		fixture.Suite != "full" && fixture.Suite != "cash" ||
		fixture.Suite == "cash" && (fixture.Lookup != "" || fixture.Submit != "") ||
		fixture.Suite == "full" && (!strings.HasPrefix(fixture.Lookup, origin+"/") || !strings.HasPrefix(fixture.Submit, origin+"/")) {
		return ParityReport{}, errParity
	}
	r := ParityReport{Schema: "gelt.barbell.paper.parity.v1", Status: "NOT_QUALIFIED", Locked: true, Route: barbell500.Route,
		Synthetic: true, Floor: OwnerBTCFloor, Suite: fixture.Suite, Verdict: "MATCH"}
	sequences := []string{"cash"}
	if fixture.Suite == "full" {
		sequences = append(sequences, "rotation", "crypto", "reserve", "reweight", "breaker", "dust")
		checks, err := parityBoundaries()
		if err != nil {
			return ParityReport{}, fmt.Errorf("boundary checks: %w", err)
		}
		r.FloorChecks = checks
	}
	for _, sequence := range sequences {
		rows, err := runParitySequence(ctx, sequence, fixture)
		if err != nil {
			return ParityReport{}, err
		}
		if ctx.Err() != nil {
			return ParityReport{}, ctx.Err()
		}
		for _, row := range rows {
			if len(row.Drift) > 0 {
				r.Verdict = "DRIFT"
			}
		}
		r.Rows = append(r.Rows, rows...)
	}
	if r.Verdict == "DRIFT" {
		return r, errParityDrift
	}
	return r, nil
}
