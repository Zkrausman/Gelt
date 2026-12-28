package barbell500

import (
	"bytes"
	"encoding/json"
	"io"
	"math"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"strconv"

	"gelt/internal/money"

	"golang.org/x/sys/unix"
)

const (
	crisisRoot     = "/home/zack/.local/share/gelt-datalake/trainval-crisis-etf-4-1d"
	crisisPin      = "14f7339472042f948d27b3d022d2b21a6f30fc00514e28460ab3faee30c7ba9a"
	crisisEnvelope = "ff5e112247703558dab4394643e182f6ebdda6b1f374927d62021fc753aa69ad"
)

var crisisFunds = []string{"GLD", "SHY", "IEF", "UUP"}

type crisisRule struct {
	id   string
	legs [2]string
}

var crisisRules = [6]crisisRule{
	{"gold", [2]string{"GLD"}}, {"short_treasury", [2]string{"SHY"}},
	{"intermediate_treasury", [2]string{"IEF"}}, {"dollar", [2]string{"UUP"}},
	{"gold_short", [2]string{"GLD", "SHY"}}, {"gold_dollar", [2]string{"GLD", "UUP"}},
}

// CrisisReport records independent, descriptive account paths. Only aggregate
// measurements leave the process. No prices, daily marks or orders are exported.
type CrisisReport struct {
	Schema              string            `json:"schema"`
	Status              string            `json:"status"`
	Route               string            `json:"route"`
	Tier3Locked         bool              `json:"tier3_locked"`
	HoldoutMaterialized bool              `json:"holdout_materialized"`
	Synthetic           bool              `json:"synthetic"`
	Split               string            `json:"split"`
	Lead                string            `json:"lead"`
	Tapes               map[string]string `json:"tape_sha256"`
	BatchWidth          int               `json:"batch_width"`
	CumulativeTrials    *int              `json:"cumulative_trials"`
	CumulativeDSR       *string           `json:"cumulative_dsr"`
	Windows             []crisisWindow    `json:"windows"`
	PassCorr            map[string]bool   `json:"pass_corr_lt_035"`
	Dispositions        map[string]string `json:"dispositions"`
}

type crisisWindow struct {
	Name         string                   `json:"window"`
	Stress       int64                    `json:"stress"`
	Observations int                      `json:"observations"`
	Sessions     int                      `json:"etf_sessions"`
	Leads        map[string]crisisAccount `json:"leads"`
	Candidates   map[string]crisisResult  `json:"candidates"`
}

type crisisAccount struct {
	Final money.Decimal `json:"final_equity"`
	Net   money.Decimal `json:"net_return"`
	MaxDD money.Decimal `json:"max_dd"`
	Fees  money.Decimal `json:"fees_usd"`
	Sides int           `json:"sides"`
	Trips int           `json:"breaker_trips"`
}

type crisisResult struct {
	crisisAccount
	crisisDetails
}

type crisisDetails struct {
	Funds       []string               `json:"funds"`
	DSR         *string                `json:"batch_local_dsr"`
	Comparisons map[string]crisisMatch `json:"lead_drawdown"`
	Pass        bool                   `json:"pass_corr_lt_035"`
}

// Keep the display fields consumable by decimal clients and provide a
// separate lossless pair for each value. Neither feeds back into scoring.
func (a crisisAccount) marshal(details *crisisDetails) ([]byte, error) {
	var row struct {
		Final money.WireDecimal    `json:"final_equity"`
		Net   money.WireDecimal    `json:"net_return"`
		MaxDD money.WireDecimal    `json:"max_dd"`
		Fees  money.WireDecimal    `json:"fees_usd"`
		Exact map[string][2]string `json:"exact"`
		Sides int                  `json:"sides"`
		Trips int                  `json:"breaker_trips"`
		*crisisDetails
	}
	row.Sides, row.Trips, row.crisisDetails = a.Sides, a.Trips, details
	row.Exact = make(map[string][2]string, 4)
	for _, field := range []struct {
		name    string
		value   money.Decimal
		display *money.WireDecimal
	}{
		{"final_equity", a.Final, &row.Final}, {"net_return", a.Net, &row.Net},
		{"max_dd", a.MaxDD, &row.MaxDD}, {"fees_usd", a.Fees, &row.Fees},
	} {
		v, err := money.NewWireDecimal(field.value, 18)
		if err != nil {
			return nil, err
		}
		*field.display = v
		q, ok := new(big.Rat).SetString(field.value.String())
		if !ok {
			return nil, errInvalid
		}
		row.Exact[field.name] = [2]string{q.Num().String(), q.Denom().String()}
	}
	return json.Marshal(row)
}

func (a crisisAccount) MarshalJSON() ([]byte, error) { return a.marshal(nil) }
func (r crisisResult) MarshalJSON() ([]byte, error)  { return r.marshal(&r.crisisDetails) }

type crisisMatch struct {
	Depth   *string       `json:"depth_pearson"`
	Returns washoutWindow `json:"returns"`
	Pass    bool          `json:"pass_corr_lt_035"`
}

// Open only fixed leaf names under the authorized directory. Never discover
// a cache by scanning a parent or follow a symlink in any component.
func crisisRead(dir int, name string) ([]byte, error) {
	fd, err := unix.Openat(dir, name, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, errStage
	}
	f := os.NewFile(uintptr(fd), name)
	defer func() { _ = f.Close() }()
	var st unix.Stat_t
	if unix.Fstat(fd, &st) != nil || st.Mode != unix.S_IFREG|0600 || int(st.Uid) != os.Geteuid() || st.Nlink != 1 || st.Size < 1 || st.Size > 1<<20 {
		return nil, errStage
	}
	raw, err := io.ReadAll(io.LimitReader(f, st.Size+1))
	if err != nil || int64(len(raw)) != st.Size {
		return nil, errStage
	}
	return raw, nil
}

type crisisHeader struct {
	Schema    string            `json:"schema"`
	Holdout   *bool             `json:"holdout_materialized"`
	End       int64             `json:"end"`
	Exclusive string            `json:"end_exclusive_utc"`
	Sessions  []int64           `json:"sessions"`
	Symbols   []string          `json:"symbols"`
	Pins      map[string]string `json:"trainval"`
}

func crisisCalendar(ts []int64) bool {
	var previous int64
	for _, t := range ts {
		if t <= previous || t >= end || t%day != 0 {
			return false
		}
		previous = t
	}
	return previous == end-day
}

// The producer hashes compact JSON without a trailing newline. Pin the
// complete envelope too, including the provenance and all four file names.
func crisisManifest(raw []byte) (crisisHeader, error) {
	var env struct {
		Manifest json.RawMessage `json:"manifest"`
		SHA      string          `json:"sha256"`
	}
	var m crisisHeader
	if digest(raw) != crisisEnvelope || json.Unmarshal(raw, &env) != nil || env.SHA != crisisPin || digest(env.Manifest) != crisisPin ||
		json.Unmarshal(env.Manifest, &m) != nil || m.Schema != "gelt.crisis-etf-train-val.v1" || m.Holdout == nil || *m.Holdout ||
		m.End != end || m.Exclusive != "2025-09-11T00:00:00Z" || !slices.Equal(m.Symbols, crisisFunds) || len(m.Pins) != 4 ||
		len(m.Sessions) != 1284 || !crisisCalendar(m.Sessions) {
		return crisisHeader{}, errInvalid
	}
	from, _ := slices.BinarySearch(m.Sessions, int64(bearStart))
	until, _ := slices.BinarySearch(m.Sessions, int64(bearEnd))
	if until-from != 251 {
		return crisisHeader{}, errInvalid
	}
	return m, nil
}

// Each payload is compact, key-sorted JSON. Round-trip with UseNumber
// before decoding to reject duplicate timestamps or overwritten arrays.
func crisisSeries(raw []byte, symbol string, sessions []int64) ([]bar, error) {
	var doc map[string]any
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if d.Decode(&doc) != nil {
		return nil, errInvalid
	}
	canonical, err := json.Marshal(doc)
	if err != nil || !bytes.Equal(raw, canonical) || doc["symbol"] != symbol || doc["venue"] != "alpaca-etf" || len(doc) != 3 {
		return nil, errInvalid
	}
	var payload struct {
		Bars []json.RawMessage `json:"bars"`
	}
	if json.Unmarshal(raw, &payload) != nil || len(payload.Bars) != len(sessions) {
		return nil, errInvalid
	}
	rows := make([]bar, 0, len(sessions))
	timestamps := make([]int64, 0, len(sessions))
	for _, rawBar := range payload.Bars {
		var r struct {
			TS            int64 `json:"ts"`
			O, H, L, C, V string
		}
		if decodeObject(rawBar, &r) != nil || !price.MatchString(r.V) {
			return nil, errInvalid
		}
		if r.TS >= end || r.TS%day != 0 {
			return nil, errCutoff
		}
		timestamps = append(timestamps, r.TS)
		var prices [4]money.Decimal
		for j, s := range []string{r.O, r.H, r.L, r.C} {
			v, err := money.Parse(s)
			if err != nil || !price.MatchString(s) || v.Sign() <= 0 {
				return nil, errInvalid
			}
			prices[j] = v
		}
		o, h, l, c := prices[0], prices[1], prices[2], prices[3]
		if l.Cmp(o) > 0 || l.Cmp(c) > 0 || h.Cmp(o) < 0 || h.Cmp(c) < 0 {
			return nil, errInvalid
		}
		rows = append(rows, bar{o, c})
	}
	if !slices.Equal(timestamps, sessions) {
		return nil, errInvalid
	}
	return rows, nil
}

func crisisPanel(path string, synthetic bool) (panel, string, error) {
	dir, err := unix.Openat2(unix.AT_FDCWD, path, &unix.OpenHow{Flags: unix.O_RDONLY | unix.O_DIRECTORY | unix.O_CLOEXEC, Resolve: unix.RESOLVE_NO_SYMLINKS})
	if err != nil {
		return panel{}, "", errStage
	}
	defer func() { _ = unix.Close(dir) }()
	var st unix.Stat_t
	if unix.Fstat(dir, &st) != nil || st.Mode != unix.S_IFDIR|0700 || int(st.Uid) != os.Geteuid() {
		return panel{}, "", errStage
	}
	raw, err := crisisRead(dir, "manifest.json")
	if err != nil {
		return panel{}, "", err
	}
	p := panel{symbols: crisisFunds, rows: map[string][]bar{}, index: map[int64]int{}}
	var m crisisHeader
	if synthetic {
		// Only the dedicated staging child accepts an invented calendar.
		if decodeObject(raw, &m) != nil || m.Schema != "gelt.crisis-etf-synthetic.v1" || m.Holdout == nil || *m.Holdout ||
			m.End != end || m.Exclusive != "2025-09-11T00:00:00Z" || !slices.Equal(m.Symbols, crisisFunds) ||
			len(m.Pins) != 4 || !calendarOK(m.Sessions, false, true) {
			return panel{}, "", errInvalid
		}
	} else if m, err = crisisManifest(raw); err != nil {
		return panel{}, "", err
	}
	for i, t := range m.Sessions {
		p.index[t] = i
	}
	for _, symbol := range crisisFunds {
		pin := m.Pins[symbol]
		if !tapePin.MatchString(pin) {
			return panel{}, "", errInvalid
		}
		data, e := crisisRead(dir, pin+".json")
		if e != nil || digest(data) != pin {
			return panel{}, "", errInvalid
		}
		rows, e := crisisSeries(data, symbol, m.Sessions)
		if e != nil {
			return panel{}, "", e
		}
		p.rows[symbol] = rows
	}
	return p, digest(raw), nil
}

// Authenticate the staged frozen inputs without constructing any neighbor
// gates. Only the 28-return path is requested below.
func crisisInputs(path, etf, cb, ap string) (coreStudy, panel, map[string]string, bool, error) {
	var s coreStudy
	synthetic := path == filepath.Dir(etf)+"/crisis"
	if defensePaths(etf, cb, ap) != nil || (!synthetic && path != crisisRoot) {
		return s, panel{}, nil, false, errStage
	}
	p, h, err := crisisPanel(path, synthetic)
	if err != nil {
		return s, panel{}, nil, false, err
	}
	t, eh, err := stagedTape(etf, nil)
	if err != nil || (t.Source == "synthetic") != synthetic || !synthetic && (t.Source != "macro" || eh != macroDigest) {
		return s, panel{}, nil, false, errInvalid
	}
	s.e, err = parse(t, false)
	if err != nil {
		return s, panel{}, nil, false, err
	}
	s.sessions = t.Sessions
	for _, ts := range t.Sessions {
		if ts >= bearStart && ts < bearEnd || ts >= start {
			if _, ok := p.index[ts]; !ok {
				return s, panel{}, nil, false, errInvalid
			}
		}
	}
	s.venues = map[string]panel{}
	pins := map[string]string{"crisis_manifest": h, "macro": eh}
	for i, venue := range []string{"coinbase", "alpaca"} {
		ct, ch, e := stagedTape([]string{cb, ap}[i], nil)
		if e != nil || !defenseInputs(t, ct, eh, ch, venue) {
			return s, panel{}, nil, false, errInvalid
		}
		c, e := parse(ct, true)
		if e != nil {
			return s, panel{}, nil, false, e
		}
		c.volCap = true
		s.venues[venue], pins[venue] = c, ch
	}
	return s, p, pins, synthetic, nil
}

type crisisSeriesStats struct {
	account               crisisAccount
	marks, returns, depth []money.Decimal
}

func crisisStats(marks []money.Decimal, r Run) crisisSeriesStats {
	s := washoutSummary(marks, r)
	path := crisisSeriesStats{account: crisisAccount{s.Final, s.Net, s.MaxDD, s.Fees, s.Sides, s.Trips}, marks: marks, returns: s.Returns, depth: make([]money.Decimal, len(marks))}
	peak := money.Int(500)
	for i, v := range marks {
		if v.Cmp(peak) > 0 {
			peak = v
		}
		path.depth[i] = one.Sub(v.Quo(peak))
	}
	return path
}

// Both legs are ETF books. The extra $225 remains idle alongside the
// existing $50 reserve. Never resize on price drift or transfer across legs.
func crisisHold(p panel, dates []int64, rule crisisRule, stress int64) (crisisSeriesStats, error) {
	books := invBooks{book(p, stress), book(p, stress)}
	limits := invLimits{capUSD, {}}
	if rule.legs[1] != "" {
		half := capUSD.Quo(money.Int(2))
		limits = invLimits{half, half}
	}
	for j, b := range books {
		b.cash, b.mark = limits[j], limits[j]
	}
	a := audit{high: money.Int(500), Run: Run{Stress: stress}}
	marks := make([]money.Decimal, len(dates))
	entered := false
	var previous int64
	for i, ts := range dates {
		if ts >= end || ts%day != 0 || ts <= previous {
			return crisisSeriesStats{}, errCutoff
		}
		previous = ts
		if k, ok := p.index[ts]; ok {
			targets := rule.legs
			if a.Halted || i == len(dates)-1 {
				targets = [2]string{}
			}
			if err := books.execute([2]int{k, k}, targets, limits, false); err != nil {
				return crisisSeriesStats{}, err
			}
			if !entered {
				if books[0].held != rule.legs[0] || books[1].held != rule.legs[1] {
					return crisisSeriesStats{}, errInvalid
				}
				entered = true
			}
		}
		marks[i] = books.equity([2]int{-1, -1}).Add(capUSD)
		if err := a.record(ts, marks[i]); err != nil {
			return crisisSeriesStats{}, err
		}
		a.Halted = a.Halted || a.hard || a.peak
	}
	for j, b := range books {
		if !entered || b.held != "" || !b.units.IsZero() || b.cash != b.mark || b.sides%2 != 0 {
			return crisisSeriesStats{}, errInvalid
		}
		a.Sides[j], a.Fees[j] = b.sides, b.fees
	}
	return crisisStats(marks, a.Run), nil
}

// Match defensePlan.bear with a fresh account and retain the post-cost
// marks for the 2022 ETF-only comparison. No crypto history exists here.
func crisisBear(s coreStudy, plan defensePlan, first, until int, stress int64) (crisisSeriesStats, error) {
	policy := pathPolicy{defense: &plan}
	books := invPair(s.e, panel{spot: true}, stress)
	a := audit{high: money.Int(500), Run: Run{Stress: stress}}
	marks := make([]money.Decimal, 0, until-first)
	for i := first; i < until; i++ {
		flat := a.Halted || i == until-1
		target := plan.symbols[i]
		if flat {
			target = ""
		}
		if err := policy.execute(books, [2]int{i, -1}, [2]string{target, ""}, invLimits{capUSD, capUSD}, false, flat); err != nil {
			return crisisSeriesStats{}, err
		}
		if err := a.record(s.sessions[i], books[0].mark.Add(money.Int(275))); err != nil {
			return crisisSeriesStats{}, err
		}
		a.Halted = a.Halted || a.hard || a.peak
		marks = append(marks, a.Final)
	}
	left := books[0]
	if left.held != "" || !left.units.IsZero() || left.cash != left.mark {
		return crisisSeriesStats{}, errInvalid
	}
	a.Sides[0], a.Fees[0] = left.sides, left.fees
	return crisisStats(marks, a.Run), nil
}

func crisisCompare(lead, candidate crisisSeriesStats) crisisMatch {
	indices := belowPeak(lead.marks)
	depth, ok := washoutPearson(selectDays(lead.depth, indices), selectDays(candidate.depth, indices))
	returns := washoutCorrelation(selectDays(lead.returns, indices), selectDays(candidate.returns, indices))
	return crisisMatch{depth, returns, ok && returns.Pass}
}

// Power sums share an integer scale. Combine balanced subtrees instead
// of successively adding fractions with increasingly large denominators.
// Element k is sum((scale * return)^k) for k=1..4. Element 0 is scale.
func crisisPowers(x []money.Decimal) [5]*big.Int {
	var out [5]*big.Int
	if len(x) == 1 {
		q, _ := new(big.Rat).SetString(x[0].String())
		out[0], out[1] = q.Denom(), q.Num()
		for k := 2; k <= 4; k++ {
			out[k] = dipProduct(out[k-1], q.Num())
		}
		return out
	}
	mid := len(x) / 2
	l, r := crisisPowers(x[:mid]), crisisPowers(x[mid:])
	out[0] = dipProduct(l[0], r[0])
	a, b := big.NewInt(1), big.NewInt(1)
	for k := 1; k <= 4; k++ {
		a.Mul(a, l[0])
		b.Mul(b, r[0])
		out[k] = new(big.Int).Add(dipProduct(l[k], b), dipProduct(r[k], a))
	}
	return out
}

// DSR is a descriptive normal approximation only. Keep central sums
// exact through fourth order. Convert dimensionless ratios only at the
// statistical boundary. No estimated statistic feeds an account or gate.
type crisisMoments struct{ sharpe, skew, kurtosis float64 }

func crisisRat(num, den *big.Int) float64 {
	v, _ := new(big.Float).SetPrec(128).Quo(new(big.Float).SetInt(num), new(big.Float).SetInt(den)).Float64()
	return v
}

func crisisMoment(x []money.Decimal) *crisisMoments {
	if len(x) < 2 {
		return nil
	}
	p := crisisPowers(x)
	n := big.NewInt(int64(len(x)))
	// For scaled observations X, form sums of (n X - sum X)^k.
	mul := func(values ...*big.Int) *big.Int {
		v := big.NewInt(1)
		for _, z := range values {
			v.Mul(v, z)
		}
		return v
	}
	s := p[1]
	v := new(big.Int).Sub(mul(n, n, p[2]), mul(n, s, s))
	if v.Sign() <= 0 {
		return nil
	}
	m3 := new(big.Int).Sub(mul(n, n, n, p[3]), mul(big.NewInt(3), n, n, s, p[2]))
	m3.Add(m3, mul(big.NewInt(2), n, s, s, s))
	m4 := new(big.Int).Sub(mul(n, n, n, n, p[4]), mul(big.NewInt(4), n, n, n, s, p[3]))
	m4.Add(m4, mul(big.NewInt(6), n, n, s, s, p[2]))
	m4.Sub(m4, mul(big.NewInt(3), n, s, s, s, s))
	return &crisisMoments{
		math.Copysign(math.Sqrt(crisisRat(mul(big.NewInt(int64(len(x)-1)), s, s), v)), float64(s.Sign())),
		math.Copysign(math.Sqrt(crisisRat(mul(n, m3, m3), mul(v, v, v))), float64(m3.Sign())),
		crisisRat(mul(n, m4), mul(v, v)),
	}
}

// Batch 36 / FLEET-786 local hurdle. The trial count includes unscorable
// candidates. Replicas at different costs and venues do not increase N.
func crisisDSR(rows []*crisisMoments, days int) []*string {
	out := make([]*string, len(rows))
	if days < 2 || len(rows) != len(crisisRules) {
		return out
	}
	var average, ss float64
	var count int
	for _, m := range rows {
		if m != nil {
			count++
			average += m.sharpe
		}
	}
	if count == 0 {
		return out
	}
	average /= float64(count)
	for _, m := range rows {
		if m != nil {
			d := m.sharpe - average
			ss += d * d
		}
	}
	sigma := 1 / math.Sqrt(float64(days-1))
	if count > 1 {
		sigma = math.Max(sigma, math.Sqrt(ss/float64(count-1)))
	}
	const gamma = 0.5772156649015329
	trials := float64(len(crisisRules))
	hurdle := sigma * math.Sqrt2 * ((1-gamma)*math.Erfcinv(2/trials) + gamma*math.Erfcinv(2/(math.E*trials)))
	for i, m := range rows {
		if m == nil {
			continue
		}
		variance := 1 - m.skew*m.sharpe + (m.kurtosis-1)*m.sharpe*m.sharpe/4
		if variance <= 0 {
			continue
		}
		z := (m.sharpe - hurdle) * math.Sqrt(float64(days-1)/variance)
		score := math.Erfc(-z/math.Sqrt2) / 2
		if !math.IsInf(score, 0) && !math.IsNaN(score) {
			text := strconv.FormatFloat(score, 'f', 9, 64)
			out[i] = &text
		}
	}
	return out
}

func (r *CrisisReport) score(p panel, dates []int64, name string, stress int64, leads map[string]crisisSeriesStats) error {
	w := crisisWindow{Name: name, Stress: stress, Observations: len(dates), Leads: map[string]crisisAccount{}, Candidates: map[string]crisisResult{}}
	for _, ts := range dates {
		if _, ok := p.index[ts]; ok {
			w.Sessions++
		}
	}
	for venue, lead := range leads {
		if len(lead.marks) != len(dates) {
			return errInvalid
		}
		w.Leads[venue] = lead.account
	}
	var moments []*crisisMoments
	for _, rule := range crisisRules {
		path, err := crisisHold(p, dates, rule, stress)
		if err != nil {
			return err
		}
		moments = append(moments, crisisMoment(path.returns))
		result := crisisResult{path.account, crisisDetails{Funds: []string{rule.legs[0]}, Pass: true, Comparisons: map[string]crisisMatch{}}}
		if rule.legs[1] != "" {
			result.Funds = append(result.Funds, rule.legs[1])
		}
		for venue, lead := range leads {
			match := crisisCompare(lead, path)
			result.Comparisons[venue] = match
			result.Pass = result.Pass && match.Pass
		}
		r.PassCorr[rule.id] = r.PassCorr[rule.id] && result.Pass
		if !result.Pass || result.Trips != 0 || stress == 2 && result.Net.Sign() <= 0 {
			r.Dispositions[rule.id] = "rejected"
		}
		w.Candidates[rule.id] = result
	}
	for i, dsr := range crisisDSR(moments, len(dates)) {
		id := crisisRules[i].id
		v := w.Candidates[id]
		v.DSR = dsr
		w.Candidates[id] = v
	}
	r.Windows = append(r.Windows, w)
	return nil
}

// CrisisConvexityScreen runs only the six registered holds and frozen leads.
func CrisisConvexityScreen(path, etf, cb, ap string) (CrisisReport, error) {
	s, p, pins, synthetic, err := crisisInputs(path, etf, cb, ap)
	if err != nil {
		return CrisisReport{}, err
	}
	r := CrisisReport{Schema: "gelt.batch37.crisis-convexity.v1", Status: "NOT_QUALIFIED", Tier3Locked: true, Route: Route, Synthetic: synthetic,
		Split: "trainval", Lead: cappedCore + "/signedvar_volcap_55_20/invvol", BatchWidth: len(crisisRules), Tapes: pins, PassCorr: map[string]bool{}, Dispositions: map[string]string{}}
	for _, rule := range crisisRules {
		r.PassCorr[rule.id] = true
		r.Dispositions[rule.id] = "active"
	}
	first, _ := slices.BinarySearch(s.sessions, int64(bearStart))
	until, _ := slices.BinarySearch(s.sessions, int64(bearEnd))
	if first < 200 || until <= first+1 {
		return CrisisReport{}, errInvalid
	}
	plan := planDefense(s.e, s.sessions, cappedCore)
	dates := make([]int64, (end-start)/day)
	for i := range dates {
		dates[i] = start + int64(i)*day
	}
	for stress := int64(1); stress <= 2; stress++ {
		bear, e := crisisBear(s, plan, first, until, stress)
		if e != nil {
			return CrisisReport{}, e
		}
		if e = r.score(p, s.sessions[first:until], "bear_2022", stress, map[string]crisisSeriesStats{"etf_only": bear}); e != nil {
			return CrisisReport{}, e
		}
		leads := map[string]crisisSeriesStats{}
		for _, venue := range []string{"coinbase", "alpaca"} {
			c := s.venues[venue]
			policy := pathPolicy{defense: &plan, window: 20, gate: btcSignedGate(c.rows["BTC/USD"])}
			marks, run, e := policy.path(s.e, c, plan.symbols, nil, "invvol", EnforceBreaker, stress)
			if e != nil {
				return CrisisReport{}, e
			}
			leads[venue] = crisisStats(marks, run)
		}
		if e = r.score(p, dates, "trainval", stress, leads); e != nil {
			return CrisisReport{}, e
		}
	}
	return r, nil
}
