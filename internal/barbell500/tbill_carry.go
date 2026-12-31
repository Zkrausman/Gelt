package barbell500

import (
	"bytes"
	"encoding/json"
	"math/big"
	"os"
	"path/filepath"
	"slices"

	"gelt/internal/money"
	"golang.org/x/sys/unix"
)

// The owner-normalized FLEET-912 dataset. The envelope, its canonical
// nested manifest and both content-addressed series are separate checks.
const (
	billRoot     = "/home/zack/.local/share/gelt-datalake/trainval-tbill-etf-2-1d"
	billEnvelope = "2a976cc172c1d794981186987ddd7fa3dea592fbc7ba0683b6d342ff6079294a"
	billManifest = "06fd9d3d026a09182eef3c055311526c27a8257ce276f29d09f6154225260e96"
)

type billOrigin struct {
	Adjustment  string `json:"adjustment"`
	Dividends   bool   `json:"dividends"`
	Feed        string `json:"feed"`
	Source      string `json:"source"`
	Splits      bool   `json:"splits"`
	Timeframe   string `json:"timeframe"`
	TotalReturn bool   `json:"total_return"`
}

type billHeader struct {
	crisisHeader
	Provenance    billOrigin `json:"provenance"`
	Timeframe     string     `json:"timeframe"`
	Total         int        `json:"total_common_sessions"`
	Count         int        `json:"trainval_sessions"`
	Start         int64      `json:"start"`
	Venue         string     `json:"venue"`
	Calendar      string     `json:"calendar_sha256"`
	StartUTC      string     `json:"start_utc"`
	Validation    int64      `json:"validation"`
	ValidationUTC string     `json:"validation_utc"`
	HoldoutEnd    int64      `json:"holdout_end"`
}

// The lake stores sorted, compact objects. Re-encoding rejects duplicate
// keys at every depth. Unlike a macro Tape, the payload has a bars array.
func billDocument(raw []byte, dst any) error {
	var obj map[string]any
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if d.Decode(&obj) != nil {
		return errInvalid
	}
	canonical, err := json.Marshal(obj)
	if err != nil || !bytes.Equal(raw, canonical) {
		return errInvalid
	}
	for k, v := range obj {
		if !fieldName.MatchString(k) || v == nil {
			return errInvalid
		}
	}
	if origin, ok := obj["provenance"].(map[string]any); ok {
		for k, v := range origin {
			if !fieldName.MatchString(k) || v == nil {
				return errInvalid
			}
		}
	}
	d = json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	return d.Decode(dst)
}

func billSeries(data []byte, symbol string, m billHeader) ([]bar, error) {
	var payload struct {
		Symbol     string            `json:"symbol"`
		Venue      string            `json:"venue"`
		Provenance billOrigin        `json:"provenance"`
		Bars       []json.RawMessage `json:"bars"`
	}
	if digest(data) != m.Pins[symbol] || billDocument(data, &payload) != nil || payload.Symbol != symbol ||
		payload.Provenance != m.Provenance || payload.Venue != "" && payload.Venue != "alpaca-etf" || len(payload.Bars) != len(m.Sessions) {
		return nil, errInvalid
	}
	rows := make([]bar, len(m.Sessions))
	for i, raw := range payload.Bars {
		var r struct {
			TS         int64
			O, H, L, C string
			V          *string
		}
		if decodeObject(raw, &r) != nil || r.TS != m.Sessions[i] || r.TS >= end || r.V != nil && !price.MatchString(*r.V) {
			return nil, errInvalid
		}
		var values [4]money.Decimal
		for j, s := range []string{r.O, r.H, r.L, r.C} {
			v, err := money.Parse(s)
			if err != nil || !price.MatchString(s) || v.Sign() <= 0 {
				return nil, errInvalid
			}
			values[j] = v
		}
		o, h, l, c := values[0], values[1], values[2], values[3]
		if o.Cmp(l) < 0 || o.Cmp(h) > 0 || c.Cmp(l) < 0 || c.Cmp(h) > 0 {
			return nil, errInvalid
		}
		rows[i] = bar{o, c}
	}
	return rows, nil
}

func loadBills(path string, synthetic bool, sessions []int64, e panel, pins map[string]string) (string, error) {
	fd, err := unix.Openat2(unix.AT_FDCWD, path, &unix.OpenHow{Flags: unix.O_RDONLY | unix.O_DIRECTORY | unix.O_CLOEXEC, Resolve: unix.RESOLVE_NO_SYMLINKS})
	if err != nil {
		return "", errStage
	}
	dir := os.NewFile(uintptr(fd), path)
	defer func() { _ = dir.Close() }()
	var st unix.Stat_t
	if unix.Fstat(fd, &st) != nil || st.Mode != unix.S_IFDIR|0700 || int(st.Uid) != os.Geteuid() {
		return "", errStage
	}
	raw, err := crisisRead(fd, "manifest.json")
	var env struct {
		Manifest json.RawMessage `json:"manifest"`
		SHA      string          `json:"sha256"`
	}
	var m billHeader
	if err != nil || !synthetic && digest(raw) != billEnvelope || billDocument(raw, &env) != nil ||
		digest(env.Manifest) != env.SHA || !synthetic && env.SHA != billManifest ||
		billDocument(env.Manifest, &m) != nil || m.Schema != "gelt.tbill-etf-train-val.v1" ||
		m.Holdout == nil || *m.Holdout || m.End != end || m.Total != 1288 || m.Timeframe != "1d" ||
		!slices.Equal(m.Sessions, sessions) || !calendarOK(m.Sessions, false, false) ||
		!slices.Equal(m.Symbols, []string{"BIL", "SGOV"}) || len(m.Pins) != 2 || m.Pins["BIL"] == m.Pins["SGOV"] ||
		m.Count != 0 && m.Count != m.Total || m.Start != 0 && m.Start != sessions[0] || m.Venue != "" && m.Venue != "alpaca-etf" {
		return "", errInvalid
	}
	p := m.Provenance
	if p.Feed != "iex" && p.Feed != "sip" || p.Adjustment != "all" || p.Timeframe != "1d" ||
		!p.Splits || !p.Dividends || !p.TotalReturn || p.Source != "" && p.Source != "alpaca:stocks" {
		return "", errInvalid
	}
	names, err := dir.Readdirnames(4)
	if err != nil || len(names) != 3 {
		return "", errStage
	}
	pins["tbill"] = env.SHA
	for _, s := range m.Symbols {
		pin := m.Pins[s]
		if !tapePin.MatchString(pin) {
			return "", errInvalid
		}
		data, err := crisisRead(fd, pin+".json")
		if err != nil {
			return "", err
		}
		rows, err := billSeries(data, s, m)
		if err != nil {
			return "", err
		}
		e.rows[s], pins[s] = rows, pin
	}
	return p.Feed, nil
}

// Real prices use the calendar-first Batch 39 reader. The separate test
// directory requires synthetic sources and the same pinned NYSE calendar.
func billInputs(path string, paths [3]string) (coreStudy, map[string]string, string, bool, error) {
	var s coreStudy
	var tapes [3]Tape
	pins := map[string]string{}
	synthetic := path != billRoot
	var err error
	if synthetic {
		if defensePaths(paths[0], paths[1], paths[2]) != nil || path != filepath.Dir(paths[0])+"/tbill" {
			return s, nil, "", false, errStage
		}
		for k, name := range []string{"macro", "coinbase", "alpaca"} {
			tapes[k], pins[name], err = stagedTape(paths[k], nil)
			if err != nil || tapes[k].Source != "synthetic" {
				return s, nil, "", false, errStage
			}
		}
	} else {
		tapes, pins, err = readSwitchInputs(paths)
		if err != nil || tapes[0].Source != "macro" || tapes[1].Source != "coinbase" || tapes[2].Source != "alpaca" {
			return s, nil, "", false, errStage
		}
	}
	s.sessions = tapes[0].Sessions
	if !calendarOK(s.sessions, false, false) {
		return s, nil, "", false, errInvalid
	}
	s.e, err = parseRows(tapes[0], false)
	if err != nil {
		return s, nil, "", false, err
	}
	s.venues = map[string]panel{}
	for k, name := range []string{"coinbase", "alpaca"} {
		c, err := parse(tapes[k+1], true)
		if err != nil {
			return s, nil, "", false, err
		}
		c.volCap = true
		s.venues[name] = c
	}
	feed, err := loadBills(path, synthetic, s.sessions, s.e, pins)
	return s, pins, feed, synthetic, err
}

type billRule struct {
	id, symbol    string
	confirm, hold int
}

var billRules = [...]billRule{
	{"idle_cash_0pct", "", 0, 0},
	{"bil_idle_confirm_5d_minhold_10d", "BIL", 5, 10},
	{"sgov_idle_confirm_5d_minhold_10d", "SGOV", 5, 10},
	{"bil_idle_confirm_10d_minhold_20d", "BIL", 10, 20},
}

type billAccount struct {
	books                    invBooks
	ctrl                     manifestControl
	audit                    audit
	rule                     billRule
	streak                   [2]int
	fees, cashSum, equitySum money.Decimal
	trips                    int
}

func newBillAccount(m overlayMarket, stress int64, rule billRule) *billAccount {
	right := m.c
	if m.first >= 0 {
		// No 2022 coin history. Its idle budget can only buy bills at ETF costs.
		right = m.e
	}
	return &billAccount{
		books: invPair(m.e, right, stress), rule: rule,
		ctrl:  manifestControl{books: invPair(m.e, m.c, stress), limits: invLimits{capUSD, capUSD}},
		audit: audit{high: money.Int(500)},
	}
}

// Count only tradable opens. A core signal resets confirmation even if
// its fill must wait. Never start a hold the window cannot complete.
func (a *billAccount) target(k, j, last int, core string) string {
	r, b := a.rule, a.books[k]
	if r.symbol == "" {
		return core
	}
	if core != "" {
		a.streak[k] = 0
	} else {
		a.streak[k]++
	}
	if b.held == r.symbol && (core == "" || j-b.entered < r.hold) ||
		a.streak[k] >= r.confirm && last-j >= r.hold {
		return r.symbol
	}
	return core
}

func (a *billAccount) breached(v money.Decimal) bool {
	return v.Cmp(money.Int(425)) <= 0 || v.Cmp(a.audit.high.Mul(money.MustParse("0.85"))) <= 0
}

// In the carry arms a projected fee breach preempts the proposed trades.
// The frozen cash control records the post-cost mark before latching.
func (a *billAccount) trade(index [2]int, targets [2]string, resize bool) error {
	left, right := *a.books[0], *a.books[1]
	next := invBooks{&left, &right}
	limits := a.ctrl.limits
	if !a.audit.Halted {
		if resize && a.rule.symbol != "" && left.held == a.rule.symbol && targets[0] == left.held {
			// Preserve the parked lot. No partial exits or add-ons that
			// reset the hold clock. Crypto can still rebalance.
			limits[0] = left.units.Mul(left.rows[left.held][index[0]].open)
		}
		if err := next.execute(index, targets, limits, resize); err != nil {
			return err
		}
		a.audit.Halted = a.rule.symbol != "" && a.breached(next.equity(index))
	}
	if a.audit.Halted {
		left, right = *a.books[0], *a.books[1]
		if err := next.execute(index, [2]string{}, a.ctrl.limits, false); err != nil {
			return err
		}
	}
	for k, b := range next {
		old, i := a.books[k], index[k]
		if a.rule.symbol == "" || i < 0 || old.held == b.held {
			continue
		}
		var fee money.Decimal
		if old.held == a.rule.symbol {
			fee = old.units.Mul(old.rows[old.held][i].open).Mul(old.sell)
			a.trips++
		} else if b.held == a.rule.symbol {
			gross := b.units.Mul(b.rows[b.held][i].open)
			if gross.Cmp(money.Int(100)) < 0 {
				return errInvalid
			}
			fee = gross.Mul(b.buy)
		}
		if fee.Cmp(b.fees.Sub(old.fees)) > 0 {
			return errInvalid
		}
		a.fees = a.fees.Add(fee)
	}
	a.books = next
	return nil
}

func (a *billAccount) advance(m overlayMarket, n, last int) error {
	ts := m.dates[n]
	j, open := m.e.index[ts]
	i := n
	if m.first >= 0 {
		j = m.first + n
		i = j
	} else if !open {
		j = -1
	}
	index := [2]int{j, i}
	before := a.books.equity(index)
	if a.rule.symbol != "" && a.breached(before) {
		a.audit.Halted = true
	}
	var targets [2]string
	var resize bool
	if !a.audit.Halted && n < len(m.dates)-1 {
		if j >= 0 {
			targets[0] = m.policy.defense.symbols[j]
		}
		if m.first < 0 {
			targets[1] = m.policy.choose(m.c, i, a.books[1].held)
			high := a.audit.Final == a.audit.high && before.Cmp(a.audit.high) >= 0
			var err error
			resize, err = a.ctrl.step(index, targets[0], high, m.policy)
			if err != nil {
				return err
			}
		} else {
			targets[1] = a.target(1, j, last, "")
		}
		if j >= 0 {
			targets[0] = a.target(0, j, last, targets[0])
		}
	}
	if err := a.trade(index, targets, resize); err != nil {
		return err
	}
	value := a.books.equity(index)
	if err := a.audit.record(ts, value); err != nil {
		return err
	}
	// FLEET-810: the control sells on the next tradable open, even if
	// equity has recovered. Never clear a latch on a later mark.
	a.audit.Halted = a.audit.Halted || a.audit.hard || a.audit.peak
	a.cashSum = a.cashSum.Add(money.Int(50)).Add(a.books[0].cash).Add(a.books[1].cash)
	a.equitySum = a.equitySum.Add(value)
	return nil
}

type TBillReport struct {
	Schema    string            `json:"schema"`
	Status    string            `json:"status"`
	Route     string            `json:"route"`
	Locked    bool              `json:"tier3_locked"`
	Holdout   bool              `json:"holdout_materialized"`
	Synthetic bool              `json:"synthetic"`
	Width     int               `json:"batch_width"`
	Tapes     map[string]string `json:"tape_sha256"`
	Feed      string            `json:"tbill_feed"`
	Sessions  int               `json:"aligned_sessions"`
	DSR       string            `json:"cumulative_dsr_note"`
	Rows      []billRow         `json:"rows"`
}

type billRow struct {
	Window       string               `json:"window"`
	Venue        string               `json:"venue"`
	Stress       int64                `json:"stress"`
	ID           string               `json:"id"`
	Observations int                  `json:"observations"`
	ETFSessions  int                  `json:"etf_sessions"`
	Net          string               `json:"net_pct"`
	Delta        string               `json:"delta_net_pp"`
	DD           string               `json:"max_dd_pct"`
	Calmar       *string              `json:"calmar"`
	Trips        int                  `json:"round_trips"`
	Fees         string               `json:"tbill_fees_usd"`
	Idle         string               `json:"idle_pct"`
	Breaker      int                  `json:"breaker_trips"`
	Exact        map[string][2]string `json:"exact"`
}

// Report decimal strings plus lossless pairs for nonterminating quotients.
// Neither rounded output nor the annualized statistic affects an account.
func (r *billRow) metrics(a *billAccount, base money.Decimal, days int64) error {
	r.Trips = a.trips
	if a.audit.Halted {
		r.Breaker = 1
	}
	r.Exact = map[string][2]string{}
	for _, f := range []struct {
		name  string
		dst   *string
		value money.Decimal
	}{
		{"net_pct", &r.Net, a.audit.Final.Sub(money.Int(500)).Quo(money.Int(5))},
		{"delta_net_pp", &r.Delta, a.audit.Final.Sub(base).Quo(money.Int(5))},
		{"max_dd_pct", &r.DD, a.audit.MaxDD.Mul(money.Int(100))},
		{"tbill_fees_usd", &r.Fees, a.fees},
		{"idle_pct", &r.Idle, a.cashSum.Mul(money.Int(100)).Quo(a.equitySum)},
	} {
		if !f.value.Valid() {
			return errInvalid
		}
		*f.dst = f.value.Fixed(18)
		if money.MustParse(*f.dst) != f.value {
			q, ok := new(big.Rat).SetString(f.value.String())
			if !ok {
				return errInvalid
			}
			r.Exact[f.name] = [2]string{q.Num().String(), q.Denom().String()}
		}
	}
	if ratio, ok := overlayCalmar(a.audit.Final, a.audit.MaxDD, days); ok {
		s := ratio.Fixed(18)
		r.Calmar = &s
	}
	return nil
}

func (r *TBillReport) compare(m overlayMarket, venue string) error {
	window, days, count := "trainval", int64(len(m.dates)), len(m.e.index)
	last := m.e.index[end-day]
	if m.first >= 0 {
		window, days, count = "bear_2022", 365, len(m.dates)
		last = m.first + count - 1
	}
	for stress := int64(1); stress <= 3; stress++ {
		var base money.Decimal
		for k, rule := range billRules {
			a := newBillAccount(m, stress, rule)
			for n := range m.dates {
				if err := a.advance(m, n, last); err != nil {
					return err
				}
				// Once every market has flattened, all remaining marks
				// equal cash. Include each in the idle ratio without trading.
				if a.audit.Halted && a.books[0].held == "" && a.books[1].held == "" {
					tail := a.audit.Final.Mul(money.Int(int64(len(m.dates) - 1 - n)))
					a.cashSum = a.cashSum.Add(tail)
					a.equitySum = a.equitySum.Add(tail)
					break
				}
			}
			for _, b := range a.books {
				if b.held != "" || !b.units.IsZero() || b.mark != b.cash {
					return errInvalid
				}
			}
			if k == 0 {
				base = a.audit.Final
			}
			row := billRow{Window: window, Venue: venue, Stress: stress, ID: rule.id, Observations: len(m.dates), ETFSessions: count}
			if err := row.metrics(a, base, days); err != nil {
				return err
			}
			r.Rows = append(r.Rows, row)
		}
	}
	return nil
}

// TBillCarryScreen runs only the four registered rules. Keep the bill
// series out of the frozen ranking and use adjusted prices exactly once.
func TBillCarryScreen(path, etf, cb, ap string) (TBillReport, error) {
	s, pins, feed, synthetic, err := billInputs(path, [3]string{etf, cb, ap})
	if err != nil {
		return TBillReport{}, err
	}
	r := TBillReport{Schema: "gelt.batch51.tbill-carry.v1", Status: "NOT_QUALIFIED", Route: Route, Locked: true,
		Synthetic: synthetic, Width: len(billRules), Feed: feed, Tapes: pins, Sessions: len(s.sessions),
		DSR: "Cumulative DSR is unknown. Four hypotheses share histories across venues and cost tiers."}
	first, _ := slices.BinarySearch(s.sessions, int64(bearStart))
	until, _ := slices.BinarySearch(s.sessions, int64(bearEnd))
	plan := planDefense(s.e, s.sessions, cappedCore)
	m := overlayMarket{e: s.e, first: first, dates: s.sessions[first:until], policy: pathPolicy{defense: &plan, window: 20}}
	if err := r.compare(m, "etf_only"); err != nil {
		return TBillReport{}, err
	}
	m.first = -1
	m.dates = make([]int64, (end-start)/day)
	for i := range m.dates {
		m.dates[i] = start + int64(i)*day
	}
	for _, venue := range []string{"coinbase", "alpaca"} {
		m.c = s.venues[venue]
		m.policy.gate = btcSignedGate(m.c.rows["BTC/USD"])
		if err := r.compare(m, venue); err != nil {
			return TBillReport{}, err
		}
	}
	return r, nil
}
