package barbell500

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"slices"

	"gelt/internal/money"
	"golang.org/x/sys/unix"
)

// ErrGICSUniverse rejects an unverified universe before reading its bars.
var ErrGICSUniverse = errors.New("SURVIVORSHIP_BIAS_UNPROVEN")

type rotationSource struct {
	dir, schema, feed, envelope, manifest string
	symbols                               []string
	lf                                    bool
}

// The Batch 8 producer includes a final LF in every digest. The normalized
// FLEET-912 producer hashes compact JSON without it.
var gicsSource = rotationSource{
	"/home/zack/.local/share/gelt-datalake/trainval-gics11-etf-16-1d",
	"gelt.gics11-etf-train-val.v1", "sip",
	"4162b83d0a32d9152e8ebc97a8a556c5baf43414044bb336e88b6f7fca053d5f",
	"11457ee4b93b5847d386daaee65e8aee97683c51f8750cb0d6a9e4a68ee9eedb",
	[]string{"BIL", "GLD", "IEF", "SPY", "TLT", "XLB", "XLC", "XLE", "XLF", "XLI", "XLK", "XLP", "XLRE", "XLU", "XLV", "XLY"}, false,
}
var macroSource = rotationSource{
	"/home/zack/.local/share/gelt-datalake/trainval-macro-etf-6-1d",
	"gelt.macro-etf-train-val.v1", "iex",
	"5331ab76f7c25e5cb90ead46562690043081993c6689555e48270541a3061309",
	"165c03412c7f95dc1b7c49aee76907492cfc0f7030984a6d7539fee3d8d5b5cf",
	[]string{"SPY", "QQQ", "SMH", "GLD", "TLT", "XLE"}, true,
}

func (s rotationSource) header(raw []byte) (billHeader, error) {
	var env struct {
		Manifest json.RawMessage `json:"manifest"`
		SHA      string          `json:"sha256"`
	}
	var m billHeader
	if digest(raw) != s.envelope {
		return m, ErrGICSUniverse
	}
	if s.lf {
		raw = bytes.TrimSuffix(raw, []byte{'\n'})
	}
	if billDocument(raw, &env) != nil || env.SHA != s.manifest || billDocument(env.Manifest, &m) != nil ||
		m.Schema != s.schema || !slices.Equal(m.Symbols, s.symbols) || len(m.Pins) != len(s.symbols) {
		return m, ErrGICSUniverse
	}
	data := env.Manifest
	if s.lf {
		data = append(data, '\n')
	}
	if digest(data) != env.SHA || m.Holdout == nil || *m.Holdout || m.End != end || m.Exclusive != "2025-09-11T00:00:00Z" ||
		!calendarOK(m.Sessions, false, false) || m.Start != m.Sessions[0] || m.Count != len(m.Sessions) ||
		(!s.lf && m.Total != m.Count) || m.Timeframe != "1d" || m.Venue != "alpaca-etf" ||
		m.Provenance != (billOrigin{Adjustment: "all", Dividends: true, Feed: s.feed, Source: "alpaca:stocks", Splits: true, Timeframe: "1d", TotalReturn: true}) {
		return m, errInvalid
	}
	seen := map[string]bool{}
	for _, sym := range s.symbols {
		h := m.Pins[sym]
		if !tapePin.MatchString(h) || seen[h] {
			return m, ErrGICSUniverse
		}
		seen[h] = true
	}
	return m, nil
}

func (s rotationSource) open() (*os.File, billHeader, error) {
	fd, err := unix.Openat2(unix.AT_FDCWD, s.dir, &unix.OpenHow{Flags: unix.O_RDONLY | unix.O_DIRECTORY | unix.O_CLOEXEC, Resolve: unix.RESOLVE_NO_SYMLINKS})
	if err != nil {
		return nil, billHeader{}, errStage
	}
	dir := os.NewFile(uintptr(fd), s.dir)
	var st unix.Stat_t
	if unix.Fstat(fd, &st) != nil || st.Mode != unix.S_IFDIR|0700 || int(st.Uid) != os.Geteuid() {
		_ = dir.Close()
		return nil, billHeader{}, errStage
	}
	raw, err := crisisRead(fd, "manifest.json")
	if err != nil {
		_ = dir.Close()
		return nil, billHeader{}, err
	}
	m, err := s.header(raw)
	if err != nil {
		_ = dir.Close()
		return nil, billHeader{}, err
	}
	names, err := dir.Readdirnames(len(s.symbols) + 2)
	if err != nil || len(names) != len(s.symbols)+1 {
		_ = dir.Close()
		return nil, billHeader{}, ErrGICSUniverse
	}
	return dir, m, nil
}

func (s rotationSource) load(dir *os.File, m billHeader) (panel, error) {
	p := panel{symbols: s.symbols, rows: map[string][]bar{}}
	for _, sym := range s.symbols {
		pin := m.Pins[sym]
		data, err := crisisRead(int(dir.Fd()), pin+".json")
		if err != nil || digest(data) != pin {
			return panel{}, errInvalid
		}
		// Authenticate original bytes before adapting the legacy LF to
		// the compact FLEET-912 decoder. Preserve the original pin map.
		h := m
		if s.lf {
			data = bytes.TrimSuffix(data, []byte{'\n'})
			h.Pins = map[string]string{sym: digest(data)}
		}
		p.rows[sym], err = billSeries(data, sym, h)
		if err != nil {
			return panel{}, err
		}
	}
	return p, nil
}

type rotationRule struct {
	id      string
	k, hold int
}

var rotationRules = [...]rotationRule{
	{"macro6_control", 1, 0},
	{"gics11_def_top1_lowvol_spy200", 1, 0},
	{"gics11_def_top2_invvol_spy200", 2, 0},
	{"gics11_def_top2_hysteresis_10d", 2, 10},
}

type rotationPick struct {
	symbol          string
	score, variance money.Decimal
}
type rotationChoice [2]rotationPick

// Only the new arms use gain / variance. Scaling all variances by 252
// cancels in both the ranking and the inverse-volatility split.
func rotationRank(p panel, i int) rotationChoice {
	var best rotationChoice
	// Apply the existing equity gate to the entire new basket.
	if equityVeto("XLE", p.rows["SPY"], i) {
		best[0].symbol = "BIL"
		return best
	}
	for _, s := range gicsSource.symbols {
		if s == "SPY" || s == "BIL" {
			continue
		}
		rows := p.rows[s]
		gain := rows[i-1].close.Quo(rows[i-121].close).Sub(one)
		if gain.Sign() <= 0 {
			continue
		}
		v := annualVariance(rows, i)
		if v.Sign() <= 0 {
			continue
		}
		x := rotationPick{s, gain.Quo(v), v}
		if x.score.Cmp(best[0].score) > 0 {
			best[1], best[0] = best[0], x
		} else if x.score.Cmp(best[1].score) > 0 {
			best[1] = x
		}
	}
	return best
}

// Solve x² vSmall <= (gross-x)² vLarge for the smaller allocation.
// Floor that leg to cents and give the other the exact residual. Test
// eligibility after entry fees, without rounding a sub-$100 leg up.
func (c rotationChoice) split(gross money.Decimal, k int) [2]money.Decimal {
	var sizes [2]money.Decimal
	if c[0].symbol == "" || gross.Cmp(money.Int(100)) < 0 {
		return sizes
	}
	sizes[0] = gross
	if k == 1 || c[1].symbol == "" {
		return sizes
	}
	small := 0
	if c[0].variance.Cmp(c[1].variance) < 0 {
		small = 1
	}
	fits := func(cents int64) bool {
		x := money.Int(cents).Quo(money.Int(100))
		y := gross.Sub(x)
		return y.Sign() >= 0 && x.Mul(x).Mul(c[small].variance).Cmp(y.Mul(y).Mul(c[1-small].variance)) <= 0
	}
	if !fits(10000) {
		return sizes
	}
	lo, hi := int64(10000), int64(11251)
	for hi-lo > 1 {
		mid := (lo + hi) / 2
		if fits(mid) {
			lo = mid
		} else {
			hi = mid
		}
	}
	sizes[small] = money.Int(lo).Quo(money.Int(100))
	sizes[1-small] = gross.Sub(sizes[small])
	return sizes
}

// Two ETF lots share one $225 sleeve. Keep the other $225 and the
// $50 reserve outside both lots, including during sales and reentry.
type rotationBasket [2]sleeve

func newRotationBasket(p panel, stress int64) rotationBasket {
	b := rotationBasket{*book(p, stress), *book(p, stress)}
	b[1].cash, b[1].mark = money.Decimal{}, money.Decimal{}
	return b
}

func (b rotationBasket) equity(i int) money.Decimal {
	return money.Int(275).Add(b[0].value(i)).Add(b[1].value(i))
}

func (b rotationBasket) fees() money.Decimal {
	return b[0].fees.Add(b[1].fees)
}

func (b *rotationBasket) liquidate(i int) error {
	for j := range b {
		leg := &b[j]
		if leg.held != "" {
			if err := (&spyFund{sleeve: leg}).sellGross(i, leg.value(i).Sub(leg.cash)); err != nil {
				return err
			}
		}
	}
	b[0].cash = b[0].cash.Add(b[1].cash)
	b[1].cash = money.Decimal{}
	return nil
}

func (b rotationBasket) holds(symbols [2]string) bool {
	return symbols == [2]string{b[0].held, b[1].held} || symbols == [2]string{b[1].held, b[0].held}
}

// A basket is filled together. Keep its lots through rank swaps and
// weight drift. A change of membership closes and reopens the basket,
// charging both sides even for a retained constituent.
func (b rotationBasket) rotate(i int, c rotationChoice, r rotationRule) (rotationBasket, error) {
	// The $100 floor governs new purchases. A change in variance alone
	// cannot evict a constituent already held by the selected basket.
	selected := [2]string{c[0].symbol}
	if r.k == 2 {
		selected[1] = c[1].symbol
	}
	if b.holds(selected) {
		return b, nil
	}
	if b[0].held != "" && b[0].held != "BIL" && c[0].symbol != "" && c[0].symbol != "BIL" && i-b[0].entered < r.hold {
		return b, nil
	}
	// Estimate proceeds for sizing without imposing a sale minimum on
	// lots that may stay in the basket. Only an actual exit needs it.
	var budget money.Decimal
	for j := range b {
		leg := &b[j]
		gross := leg.value(i).Sub(leg.cash)
		budget = budget.Add(leg.cash).Add(gross.Mul(one.Sub(leg.sell)))
	}
	if budget.Cmp(capUSD) > 0 {
		budget = capUSD
	}
	factor := one.Add(b[0].buy)
	sizes := c.split(budget.Quo(factor), r.k)
	var targets [2]string
	for j, size := range sizes {
		if size.Sign() > 0 {
			targets[j] = c[j].symbol
		}
	}
	// A fresh split can also fall back to the incumbent single fund.
	if b.holds(targets) {
		return b, nil
	}
	next := b
	if err := next.liquidate(i); err != nil {
		return b, err
	}
	next[1].cash = sizes[1].Mul(factor)
	next[0].cash = next[0].cash.Sub(next[1].cash)
	for j, sym := range targets {
		if sym == "" {
			continue
		}
		leg := &next[j]
		invBuy(leg, i, sym, sizes[j].Mul(factor))
		if leg.held != sym || leg.cash.Sign() < 0 || !leg.units.Valid() || leg.units.Mul(leg.rows[sym][i].open) != sizes[j] {
			return b, errInvalid
		}
	}
	return next, nil
}

type rotationAccount struct {
	basket             rotationBasket
	audit              audit
	cashSum, equitySum money.Decimal
	counts             map[string]int
}

func (a *rotationAccount) advance(ts int64, i int, c rotationChoice, r rotationRule, last bool) error {
	b := a.basket
	control := r == rotationRules[0]
	breached := func(v money.Decimal) bool {
		return v.Cmp(money.Int(425)) <= 0 || v.Cmp(a.audit.high.Mul(money.MustParse("0.85"))) <= 0
	}
	before := b.equity(i)
	if !control && breached(before) {
		a.audit.Halted = true
	}
	next := b
	if !a.audit.Halted && !last {
		var err error
		next, err = b.rotate(i, c, r)
		if err != nil {
			return err
		}
		if !control && breached(next.equity(i)) {
			a.audit.Halted = true
		}
	}
	if a.audit.Halted || last {
		next = b
		if err := next.liquidate(i); err != nil {
			return err
		}
	}
	value := next.equity(i)
	fees := next.fees().Sub(b.fees())
	if fees.Sign() < 0 || !next.fees().Valid() || value.Add(fees) != before {
		return errInvalid
	}
	if err := a.audit.record(ts, value); err != nil {
		return err
	}
	// The frozen cash control latches on the post-cost mark and sells
	// at the next open even if the gap has reversed (FLEET-913).
	a.audit.Halted = a.audit.Halted || a.audit.hard || a.audit.peak
	a.basket = next
	for _, leg := range next {
		if leg.held != "" {
			a.counts[leg.held]++
		}
	}
	return nil
}

// GICS11Report describes four locked offline ETF rules at three side costs.
type GICS11Report struct {
	Schema      string            `json:"schema"`
	Status      string            `json:"status"`
	Route       string            `json:"route"`
	Locked      bool              `json:"tier3_locked"`
	Holdout     bool              `json:"holdout_materialized"`
	Synthetic   bool              `json:"synthetic"`
	Width       int               `json:"batch_width"`
	Manifests   map[string]string `json:"manifest_sha256"`
	Feed        string            `json:"gics11_feed"`
	ControlFeed string            `json:"macro6_feed"`
	Timeframe   string            `json:"timeframe"`
	Adjustment  string            `json:"adjustment"`
	Sessions    int               `json:"aligned_sessions"`
	End         int64             `json:"end_exclusive"`
	DSR         string            `json:"cumulative_dsr_note"`
	Rows        []rotationRow     `json:"rows"`
}

type rotationRow struct {
	Window       string   `json:"window"`
	Stress       int64    `json:"stress"`
	ID           string   `json:"id"`
	Observations int      `json:"observations"`
	Sessions     int      `json:"etf_sessions"`
	Net          string   `json:"net_pct"`
	DD           string   `json:"max_dd_pct"`
	Calmar       *string  `json:"calmar"`
	Sides        int      `json:"turnover_sides"`
	Fees         string   `json:"fees_usd"`
	Idle         string   `json:"idle_pct"`
	Breaker      int      `json:"breaker_trips"`
	Top          []string `json:"top_held_symbols"`
}

func (a *rotationAccount) summarize(row *rotationRow, days int64) error {
	for _, leg := range a.basket {
		if leg.held != "" || !leg.units.IsZero() || leg.sides%2 != 0 {
			return errInvalid
		}
		row.Sides += leg.sides
	}
	if a.audit.Halted {
		row.Breaker = 1
	}
	row.Fees = a.basket.fees().Fixed(18)
	row.Net = a.audit.Final.Sub(money.Int(500)).Quo(money.Int(5)).Fixed(18)
	row.DD = a.audit.MaxDD.Mul(money.Int(100)).Fixed(18)
	row.Idle = a.cashSum.Mul(money.Int(100)).Quo(a.equitySum).Fixed(18)
	if v, ok := overlayCalmar(a.audit.Final, a.audit.MaxDD, days); ok {
		x := v.Fixed(18)
		row.Calmar = &x
	}
	row.Top = []string{}
	for s := range a.counts {
		row.Top = append(row.Top, s)
	}
	slices.Sort(row.Top)
	slices.SortStableFunc(row.Top, func(x, y string) int { return a.counts[y] - a.counts[x] })
	row.Top = row.Top[:min(3, len(row.Top))]
	return nil
}

func rotationReplay(p panel, sessions []int64, plan []rotationChoice, r rotationRule, stress int64, bear bool) (rotationRow, error) {
	a := rotationAccount{basket: newRotationBasket(p, stress), audit: audit{high: money.Int(500), Run: Run{Final: money.Int(500)}}, counts: map[string]int{}}
	row := rotationRow{ID: r.id, Stress: stress, Window: "trainval"}
	from, until, days := int64(start), int64(end), int64((end-start)/day)
	if bear {
		row.Window, from, until, days = "bear_2022", bearStart, bearEnd, 365
	}
	i, _ := slices.BinarySearch(sessions, from)
	stop, _ := slices.BinarySearch(sessions, until)
	row.Sessions = stop - i
	for ts := from; ts < until; ts += day {
		if i < stop && sessions[i] == ts {
			if err := a.advance(ts, i, plan[i], r, i == stop-1); err != nil {
				return row, err
			}
			i++
		} else if bear {
			continue
		}
		// Carry the previous open mark on closed Train+Val days.
		row.Observations++
		a.cashSum = a.cashSum.Add(money.Int(275)).Add(a.basket[0].cash).Add(a.basket[1].cash)
		a.equitySum = a.equitySum.Add(a.audit.Final)
	}
	if row.Observations == 0 || i != stop {
		return row, errInvalid
	}
	err := a.summarize(&row, days)
	return row, err
}

// GICS11RotationScreen reads only the two owner-pinned pre-cutoff roots.
// Both full calendars must authenticate before either price panel opens.
func GICS11RotationScreen() (GICS11Report, error) {
	var r GICS11Report
	g, gm, err := gicsSource.open()
	if err != nil {
		return r, err
	}
	defer func() { _ = g.Close() }()
	m, mm, err := macroSource.open()
	if err != nil {
		return r, err
	}
	defer func() { _ = m.Close() }()
	if !slices.Equal(gm.Sessions, mm.Sessions) {
		return r, errInvalid
	}
	sectors, err := gicsSource.load(g, gm)
	if err != nil {
		return r, err
	}
	macro, err := macroSource.load(m, mm)
	if err != nil {
		return r, err
	}
	sessions := gm.Sessions
	r = GICS11Report{Schema: "gelt.batch52.gics11-rotation.v1", Status: "NOT_QUALIFIED", Route: Route, Locked: true, Width: len(rotationRules),
		Manifests: map[string]string{"gics11": gicsSource.manifest, "macro6": macroSource.manifest},
		Feed:      gm.Provenance.Feed, ControlFeed: mm.Provenance.Feed, Timeframe: gm.Timeframe, Adjustment: gm.Provenance.Adjustment, Sessions: len(sessions), End: end,
		DSR: "Cumulative DSR is unknown. Four hypotheses share histories across cost tiers. No qualification or activation."}
	control := planDefense(macro, sessions, cappedCore)
	base, rank := make([]rotationChoice, len(sessions)), make([]rotationChoice, len(sessions))
	for i, ts := range sessions {
		if ts >= bearStart && ts < bearEnd || ts >= start {
			base[i][0].symbol = control.symbols[i]
			rank[i] = rotationRank(sectors, i)
		}
	}
	for _, bear := range []bool{true, false} {
		for stress := int64(1); stress <= 3; stress++ {
			for k, rule := range rotationRules {
				p, plan := sectors, rank
				if k == 0 {
					p, plan = macro, base
				}
				row, err := rotationReplay(p, sessions, plan, rule, stress, bear)
				if err != nil {
					return GICS11Report{}, err
				}
				r.Rows = append(r.Rows, row)
			}
		}
	}
	return r, nil
}
