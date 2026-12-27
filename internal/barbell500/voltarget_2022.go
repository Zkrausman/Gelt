package barbell500

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"

	"gelt/internal/money"

	"golang.org/x/sys/unix"
)

const (
	volTarget      = "macro6_lowvol_voltarget12"
	cappedCore     = "macro6_lowvol_spy200_cap225"
	floorOnly      = "floor_only_control"
	lowVolControl  = "macro6_lowvol_60"
	bearStart      = 1640995200 // 2022-01-01 UTC
	bearEnd        = 1672531200 // 2023-01-01 UTC
	macroDigest    = "f0bfc56917144df71de247f902582754adae4bb6f1319ea02b47e1e3e782f09d"
	coinbaseDigest = "02ced1772c280b273319d47a7a3b31875b780aa85700ce12ec86cc95d231e01d"
	alpacaDigest   = "f8bc0ae4cc37b01e202524316a8ff89b203bd33b62890f8444506eef70112684"
)

// Use the selected fund's last 20 completed close-to-close simple
// returns. invVariance returns 400 times population variance.
func annualVariance(rows []bar, i int) money.Decimal {
	var closes [21]money.Decimal
	for j, row := range rows[i-21 : i] {
		closes[j] = row.close
	}
	return invVariance(closes[:]).Mul(money.Int(252)).Quo(money.Int(400))
}

// The largest whole cent x satisfying x² * annual variance <=
// (22500 * 0.12)². Never round a sub-floor target up to $100.
func targetGross(variance money.Decimal) money.Decimal {
	lo, hi := int64(0), int64(22501)
	for hi-lo > 1 {
		x := (lo + hi) / 2
		if variance.Mul(money.Int(x*x)).Cmp(money.Int(2700*2700)) <= 0 {
			lo = x
		} else {
			hi = x
		}
	}
	return money.Int(lo).Quo(money.Int(100))
}

func equityVeto(symbol string, spy []bar, i int) bool {
	if symbol != "QQQ" && symbol != "SMH" && symbol != "XLE" {
		return false
	}
	if i < 200 {
		return true
	}
	var sum money.Decimal
	for _, r := range spy[i-200 : i] {
		sum = sum.Add(r.close)
	}
	return spy[i-1].close.Mul(money.Int(200)).Cmp(sum) <= 0
}

type defenseDay struct {
	gross       money.Decimal
	floor, veto bool
}

type defensePlan struct {
	variant string
	symbols []string
	days    []defenseDay
}

func planDefense(e panel, sessions []int64, variant string) defensePlan {
	p := defensePlan{variant, make([]string, len(sessions)), make([]defenseDay, len(sessions))}
	for i, ts := range sessions {
		if ts < bearStart || ts >= bearEnd && ts < start {
			continue
		}
		s := lowVolWinner(e, i)
		if s == "" {
			continue
		}
		d := &p.days[i]
		switch variant {
		case volTarget, floorOnly:
			d.gross = targetGross(annualVariance(e.rows[s], i))
			if d.gross.Cmp(money.Int(100)) < 0 {
				d.floor = true
				continue
			}
		case cappedCore:
			if equityVeto(s, e.rows["SPY"], i) {
				d.veto = true
				continue
			}
		}
		p.symbols[i] = s
	}
	return p
}

// Gross exposure and transaction costs are distinct. Fund fees from
// sleeve cash, reducing a buy only if cash is insufficient. Minimum
// sales are $10, so a smaller required trim sells $10 conservatively.
func rebalanceTarget(b *sleeve, i int, symbol string, target money.Decimal) error {
	before, fees, old := b.value(i), b.fees, b.held
	held := before.Sub(b.cash)
	if target.Cmp(b.floor) < 0 {
		symbol = ""
	}
	if old != "" && (old != symbol || held.Cmp(target) > 0) {
		sale := held
		if old == symbol {
			sale = held.Sub(target)
			if sale.Cmp(money.Int(10)) < 0 {
				sale = money.Int(10)
			}
		}
		if err := (&spyFund{sleeve: b}).sellGross(i, sale); err != nil {
			return err
		}
	}
	held = b.value(i).Sub(b.cash)
	if symbol != "" && held.Cmp(target) < 0 {
		// invBuy takes a fee-inclusive limit and checks the gross add floor.
		limit := held.Add(target.Sub(held).Mul(one.Add(b.buy)))
		invBuy(b, i, symbol, limit)
	}
	if old != b.held {
		b.switches++
	}
	b.mark = b.value(i)
	if b.cash.Sign() < 0 || !b.mark.Valid() || !b.fees.Valid() || !b.units.Valid() ||
		b.mark.Add(b.fees.Sub(fees)) != before || b.mark.Sub(b.cash).Cmp(target) > 0 {
		return errInvalid
	}
	return nil
}

type exposure struct {
	Sessions  int `json:"etf_sessions"`
	Invested  int `json:"invested_sessions"`
	FloorCash int `json:"floor_cash_sessions"`
	VetoCash  int `json:"spy_veto_sessions"`
	Unfunded  int `json:"unfunded_sessions"`
}

func (p pathPolicy) execute(books invBooks, index [2]int, targets [2]string, limits invLimits, resize, flat bool) error {
	j := index[0]
	if p.defense == nil || j < 0 {
		return books.execute(index, targets, limits, resize)
	}
	d := p.defense.days[j]
	if p.defense.variant == volTarget {
		if err := rebalanceTarget(books[0], j, targets[0], d.gross); err != nil {
			return err
		}
		// ETF already marked. No cross-sleeve transfers in the fixed book.
		index[0] = -1
	}
	if err := books.execute(index, targets, limits, resize); err != nil {
		return err
	}
	if x := p.exposure; x != nil {
		x.Sessions++
		switch {
		case books[0].held != "":
			x.Invested++
		case flat:
		case d.floor:
			x.FloorCash++
		case d.veto:
			x.VetoCash++
		case targets[0] != "":
			x.Unfunded++
		}
	}
	return nil
}

type defenseTier struct {
	Run
	exposure
	Net   money.Decimal `json:"net_return"`
	Trips int           `json:"breaker_trips"`
}

func (t *defenseTier) finish(r Run) {
	t.Run = r
	t.Net = r.Final.Quo(money.Int(500)).Sub(one)
	dates := make(map[string]bool)
	for _, list := range [][]string{r.Hard, r.Peak} {
		for _, date := range list {
			dates[date] = true
		}
	}
	t.Trips = len(dates)
}

type bearStress struct {
	Tiers  [3]defenseTier `json:"tiers"`
	Passed bool           `json:"passed"`
}

func (b *bearStress) score() {
	b.Passed = true
	for i, t := range b.Tiers {
		if t.Stress != int64(i+1) || t.Sessions == 0 || t.MaxDD.Cmp(money.MustParse("0.12")) >= 0 ||
			t.Trips != 0 || t.Halted || t.Dust != 0 {
			b.Passed = false
		}
	}
}

// Independent $500 start, $225 ETF book, $275 idle. No crypto calendar,
// positions or marks from the combined period enter this path.
func (plan defensePlan) bear(e panel, sessions []int64) (bearStress, error) {
	first, _ := slices.BinarySearch(sessions, int64(bearStart))
	until, _ := slices.BinarySearch(sessions, int64(bearEnd))
	if first < 200 || until <= first+1 {
		return bearStress{}, errInvalid
	}
	var b bearStress
	for k := range b.Tiers {
		t := &b.Tiers[k]
		p := pathPolicy{defense: &plan, exposure: &t.exposure}
		a := audit{high: money.Int(500), Run: Run{Stress: int64(k + 1), Hard: []string{}, Peak: []string{}}}
		books := invPair(e, panel{spot: true}, a.Stress)
		left := books[0]
		for i := first; i < until; i++ {
			old := left.held
			flat := a.Halted || i == until-1
			s := plan.symbols[i]
			if flat {
				s = ""
			}
			if err := p.execute(books, [2]int{i, -1}, [2]string{s, ""}, invLimits{capUSD, capUSD}, false, flat); err != nil {
				return bearStress{}, err
			}
			if a.Halted && old != "" {
				a.Flattened = map[string]string{old: time.Unix(sessions[i], 0).UTC().Format(time.DateOnly)}
			}
			if err := a.record(sessions[i], left.mark.Add(money.Int(275))); err != nil {
				return bearStress{}, err
			}
			a.Halted = a.Halted || a.hard || a.peak
		}
		if left.held != "" || !left.units.IsZero() || left.mark != left.cash {
			return bearStress{}, errInvalid
		}
		a.Sides[0], a.Switches[0], a.Fees[0] = left.sides, left.switches, left.fees
		t.finish(a.Run)
	}
	b.score()
	return b, nil
}

type defenseVenue struct {
	Tiers [3]defenseTier `json:"tiers"`
	Gates Gates          `json:"trainval_gates"`
}

func (plan defensePlan) combined(e, c panel, allocator string) (defenseVenue, error) {
	var v defenseVenue
	var checks [3]QualificationRun
	p := pathPolicy{window: 20, gate: btcSignedGate(c.rows["BTC/USD"]), defense: &plan}
	for i := range v.Tiers {
		t := &v.Tiers[i]
		p.exposure = &t.exposure
		_, r, err := p.path(e, c, plan.symbols, nil, allocator, EnforceBreaker, int64(i+1))
		if err != nil {
			return defenseVenue{}, err
		}
		t.finish(r)
		checks[i] = QualificationRun{Net: t.Net, MaxDD: r.MaxDD, Hard: r.Hard, Peak: r.Peak, Halted: r.Halted, Dust: r.Dust}
	}
	v.Gates = strictGates(checks)
	return v, nil
}

func defenseReplay(variant, allocator string) replayFunc {
	return func(etf, crypto Tape, mode Mode) (Result, error) {
		if mode != EnforceBreaker {
			return Result{}, errInvalid
		}
		e, c, err := skewPanels(etf, crypto, mode)
		if err != nil {
			return Result{}, err
		}
		v, err := planDefense(e, etf.Sessions, variant).combined(e, c, allocator)
		if err != nil {
			return Result{}, err
		}
		r := Result{Tier3Locked: true, Route: Route, Source: crypto.Source, MinHoldSessions: 1}
		for _, t := range v.Tiers {
			r.Runs = append(r.Runs, t.Run)
		}
		return r, nil
	}
}

func defenseInputs(etf, crypto Tape, eHash, cHash, venue string) bool {
	if etf.Source == "synthetic" {
		return crypto.Source == "synthetic"
	}
	return etf.Source == "macro" && eHash == macroDigest && crypto.Source == venue &&
		(venue == "coinbase" && cHash == coinbaseDigest || venue == "alpaca" && cHash == alpacaDigest)
}

type defenseCase struct {
	Variant   string                  `json:"etf_variant"`
	Allocator string                  `json:"allocator"`
	Bear      bearStress              `json:"etf_only_2022"`
	Venues    map[string]defenseVenue `json:"trainval"`
	Passed    bool                    `json:"all_passed"`
}

// VolTargetReport compares fixed rules. A successful historical stress
// screen conveys no qualification, selection or deployment authority.
type VolTargetReport struct {
	Status         string            `json:"status"`
	Route          string            `json:"route"`
	Tier3Locked    bool              `json:"tier3_locked"`
	Synthetic      bool              `json:"synthetic"`
	Split          string            `json:"split"`
	EnforceBreaker bool              `json:"enforce_breaker"`
	Tapes          map[string]string `json:"tape_sha256"`
	Cases          []defenseCase     `json:"cases"`
}

var (
	stageDir = regexp.MustCompile(`^/tmp/gelt-trainval-[A-Za-z0-9]{6,16}$`)
	errStage = errors.New("expected private Train+Val staging paths")
)

// Check every path lexically before even inspecting the directory. Only
// accept the three exports of the isolated reader, never a raw lake path.
// Compare the original strings to exclude aliases through "." or "..".
func defensePaths(etf string, crypto ...string) error {
	dir := filepath.Dir(etf)
	if !stageDir.MatchString(dir) || etf != dir+"/macro.json" {
		return errStage
	}
	cb, ap := dir+"/coinbase.json", dir+"/alpaca.json"
	if len(crypto) == 1 && (crypto[0] == cb || crypto[0] == ap) ||
		len(crypto) == 2 && crypto[0] == cb && crypto[1] == ap {
		return nil
	}
	return errStage
}

// Anchor the one-component leaf lookup to an owned, private directory.
// Neither level follows symlinks. Reject aliases and non-regular inputs
// before reading any bytes, then verify the exact source and content pin.
func stagedTape(path string, pin *string) (Tape, string, error) {
	dir, err := unix.Open(filepath.Dir(path), unix.O_RDONLY|unix.O_CLOEXEC|unix.O_DIRECTORY|unix.O_NOFOLLOW, 0)
	if err != nil {
		return Tape{}, "", errStage
	}
	defer func() { _ = unix.Close(dir) }()
	var info unix.Stat_t
	if unix.Fstat(dir, &info) != nil || int(info.Uid) != os.Geteuid() || info.Mode&0777 != 0700 {
		return Tape{}, "", errStage
	}
	name := filepath.Base(path)
	fd, err := unix.Openat(dir, name, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return Tape{}, "", errStage
	}
	f := os.NewFile(uintptr(fd), name)
	defer func() { _ = f.Close() }()
	const limit = 1 << 20
	if unix.Fstat(fd, &info) != nil || int(info.Uid) != os.Geteuid() || info.Mode&unix.S_IFMT != unix.S_IFREG ||
		info.Mode&0777 != 0600 || info.Nlink != 1 || info.Size > limit {
		return Tape{}, "", errStage
	}
	raw, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(raw) > limit {
		return Tape{}, "", errStage
	}
	t, h, err := decodeTrainvalTape(raw, pin)
	if err != nil {
		return Tape{}, "", err
	}
	if t.Source != "synthetic" && name != t.Source+".json" {
		return Tape{}, "", errStage
	}
	return t, h, nil
}

// VolTargetStress validates all inputs before evaluating any candidate.
func VolTargetStress(etfPath, coinbasePath, alpacaPath string) (VolTargetReport, error) {
	if err := defensePaths(etfPath, coinbasePath, alpacaPath); err != nil {
		return VolTargetReport{}, err
	}
	etf, eh, err := stagedTape(etfPath, nil)
	if err != nil {
		return VolTargetReport{}, err
	}
	if etf.Source != "synthetic" && (etf.Source != "macro" || eh != macroDigest) {
		return VolTargetReport{}, errInvalid
	}
	r := VolTargetReport{Status: "NOT_QUALIFIED", Route: Route, Tier3Locked: true, Synthetic: etf.Source == "synthetic",
		Split: "trainval", EnforceBreaker: true, Tapes: map[string]string{"macro": eh}}
	e, err := parse(etf, false)
	if err != nil {
		return VolTargetReport{}, err
	}
	venues := make(map[string]panel)
	for _, v := range []struct{ name, path string }{{"coinbase", coinbasePath}, {"alpaca", alpacaPath}} {
		t, h, err := stagedTape(v.path, nil)
		if err != nil {
			return VolTargetReport{}, err
		}
		if !defenseInputs(etf, t, eh, h, v.name) {
			return VolTargetReport{}, errInvalid
		}
		c, err := parse(t, true)
		if err != nil {
			return VolTargetReport{}, err
		}
		c.volCap = true
		venues[v.name], r.Tapes[v.name] = c, h
	}
	for _, rule := range [][2]string{
		{lowVolControl, "fixed_25bp"}, {floorOnly, "fixed_25bp"}, {volTarget, "fixed_25bp"},
		{lowVolControl, "invvol"}, {cappedCore, "invvol"},
	} {
		plan := planDefense(e, etf.Sessions, rule[0])
		b, err := plan.bear(e, etf.Sessions)
		if err != nil {
			return VolTargetReport{}, err
		}
		row := defenseCase{rule[0], rule[1], b, make(map[string]defenseVenue), b.Passed}
		for name, c := range venues {
			v, err := plan.combined(e, c, rule[1])
			if err != nil {
				return VolTargetReport{}, err
			}
			row.Venues[name] = v
			row.Passed = row.Passed && v.Gates.Passed
		}
		r.Cases = append(r.Cases, row)
	}
	return r, nil
}
