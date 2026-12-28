package barbell500

import (
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"

	"gelt/internal/money"

	"golang.org/x/sys/unix"
)

type switchRule struct {
	ID     string `json:"id"`
	Hold   int    `json:"min_hold_sessions"`
	Margin int    `json:"score_margin_pct"`
}

var switchRules = [...]switchRule{
	{"baseline_1d", 1, 0},
	{"min_hold_5d", 5, 0},
	{"score_margin_25pct", 1, 25},
	{"min_hold_5d_margin_25pct", 5, 25},
}

// challenger is the frozen winner after the SPY veto. Cash exits and
// a veto on the incumbent take precedence over both retention tests.
func (r switchRule) target(e panel, i, entered int, held, challenger string) string {
	if challenger == "" || held == "" || challenger == held || equityVeto(held, e.rows["SPY"], i) {
		return challenger
	}
	if i-entered < r.Hold {
		return held
	}
	if r.Margin != 0 {
		next, current := lowVolScore(e.rows[challenger], i), lowVolScore(e.rows[held], i)
		if !r.clears(next, current) {
			return held
		}
	}
	return challenger
}

func (r switchRule) clears(next, current money.Decimal) bool {
	return next.Mul(money.Int(100)).Cmp(current.Mul(money.Int(int64(100+r.Margin)))) >= 0
}

type HysteresisReport struct {
	Schema         string            `json:"schema"`
	Status         string            `json:"status"`
	Route          string            `json:"route"`
	Locked         bool              `json:"tier3_locked"`
	Synthetic      bool              `json:"synthetic"`
	EnforceBreaker bool              `json:"enforce_breaker"`
	Tapes          map[string]string `json:"tape_sha256"`
	Rules          []switchRule      `json:"rules"`
	Rows           []switchRow       `json:"rows"`
}

type switchRow struct {
	Window  string        `json:"window"`
	Venue   string        `json:"venue"`
	Stress  int64         `json:"stress"`
	ID      string        `json:"id"`
	Bars    int           `json:"observations"`
	Metrics switchMetrics `json:"metrics"`
	Delta   switchMetrics `json:"delta_vs_baseline_1d"`
}

// Exact rational strings also accommodate differences with denominators
// longer than the journal's single-value limit.
type switchMetrics struct {
	Switches  int     `json:"etf_switches"`
	Rotations int     `json:"etf_to_etf"`
	Fees      string  `json:"etf_fees_usd"`
	Net       string  `json:"net_pct"`
	DD        string  `json:"max_dd_pct"`
	Calmar    *string `json:"calmar"`
	Trips     int     `json:"breaker_trips"`
}

type switchRun struct {
	*overlayAccount
	rotations int
	calmar    money.Decimal
	defined   bool
}

func (a switchRun) minus(b switchRun) switchMetrics {
	x, y := a.lead[0], b.lead[0]
	v := switchMetrics{
		Switches: x.switches - y.switches, Rotations: a.rotations - b.rotations,
		Fees: x.fees.Sub(y.fees).String(),
		Net:  a.audit.Final.Sub(b.audit.Final).Quo(money.Int(5)).String(),
		DD:   a.audit.MaxDD.Sub(b.audit.MaxDD).Mul(money.Int(100)).String(),
	}
	if a.defined && b.defined {
		value := a.calmar.Sub(b.calmar).String()
		v.Calmar = &value
	}
	if a.audit.Halted {
		v.Trips++
	}
	if b.audit.Halted {
		v.Trips--
	}
	return v
}

// Feed the current open's decision into the frozen full-size lead. Track
// actual entry changes separately because an InvVol add updates sleeve.entered.
func (r switchRule) replay(m overlayMarket, stress int64) (switchRun, error) {
	a := switchRun{overlayAccount: newOverlay(m, overlayAllocations[0], stress)}
	frozen := m.policy.defense.symbols
	plan := defensePlan{variant: cappedCore, symbols: make([]string, len(frozen))}
	m.policy.defense = &plan
	a.audit.Stress = stress
	entered := -1
	for n, ts := range m.dates {
		i, open := m.e.index[ts]
		if m.first >= 0 {
			i, open = m.first+n, true
		}
		old := a.lead[0].held
		previous := [2]string{old, a.lead[1].held}
		halted := a.audit.Halted
		if open && !a.audit.Halted && n != len(m.dates)-1 {
			plan.symbols[i] = r.target(m.e, i, entered, old, frozen[i])
		}
		if err := a.advance(m, n); err != nil {
			return switchRun{}, err
		}
		if halted {
			for k, b := range a.lead {
				if previous[k] != "" && b.held == "" {
					if a.audit.Flattened == nil {
						a.audit.Flattened = map[string]string{}
					}
					a.audit.Flattened[previous[k]] = time.Unix(ts, 0).UTC().Format(time.DateOnly)
				}
			}
		}
		if held := a.lead[0].held; old != held && held != "" {
			entered = i
			if old != "" {
				a.rotations++
			}
		}
	}
	for _, b := range a.lead {
		if b.held != "" || !b.units.IsZero() || b.mark != b.cash {
			return switchRun{}, errInvalid
		}
	}
	days := int64(len(m.dates))
	if m.first >= 0 {
		days = 365
	}
	a.calmar, a.defined = overlayCalmar(a.audit.Final, a.audit.MaxDD, days)
	return a, nil
}

func (a switchRun) matches(r Run) bool {
	if a.audit.Stress != r.Stress || a.audit.Dust != r.Dust || !maps.Equal(a.audit.Flattened, r.Flattened) ||
		a.audit.Final != r.Final || a.audit.MaxDD != r.MaxDD || a.audit.Halted != r.Halted ||
		!slices.Equal(a.audit.Hard, r.Hard) || !slices.Equal(a.audit.Peak, r.Peak) {
		return false
	}
	for i, b := range a.lead {
		if b.switches != r.Switches[i] || b.fees != r.Fees[i] || b.sides != r.Sides[i] {
			return false
		}
	}
	return true
}

func (report *HysteresisReport) compare(m overlayMarket, venue string, tiers [3]defenseTier) error {
	window := "trainval"
	if m.first >= 0 {
		window = "bear_2022"
	}
	for _, tier := range tiers {
		var base switchRun
		initial := switchRun{overlayAccount: newOverlay(m, overlayAllocations[0], tier.Stress), defined: true}
		initial.audit.Final = money.Int(500)
		for k, rule := range switchRules {
			run, err := rule.replay(m, tier.Stress)
			if err != nil {
				return err
			}
			if k == 0 {
				if !run.matches(tier.Run) {
					return errInvalid
				}
				base = run
			}
			report.Rows = append(report.Rows, switchRow{window, venue, tier.Stress, rule.ID, len(m.dates), run.minus(initial), run.minus(base)})
		}
	}
	return nil
}

// Every export puts the entire UTC calendar before "bars". Authenticate
// the ordered set of names, sizes and all three calendar prefixes before
// reading even one price. The second set pins only the weekend CLI fixture.
type switchPin struct {
	size, prefix int
	header, full string
}

var switchExports = [3]switchPin{
	{163185, 14254, "dbcd11b7b8b90be7c437e75e394dc2613169cd37ac829a713e6a337dfc6bd439", "c2a4cba65ab0550b518ba29826e198e04419bd91fa3ef62da296d7cd28ceb889"},
	{52417, 10220, "61a8a85d4412cffacc6e415a699bab1ef4cc1cd169576d502b2583e02a83ad9f", "4bf955cc65c3ad0cd3c8f3d3f793f33055357cf914f803e8d0eac7d2420954e1"},
	{56858, 10218, "261646e07b6a1c654b75f03b892f4f11c3c7443f546984d7e090cf5ecc457be8", "903f12c98274ac1027fcbd6c9f302bf6fff476e11753ef80577f881718dd61ed"},
}

var switchFixture = [3]switchPin{
	{116324, 13543, "f9d6d009796a74bb57e8810ca5c40701de4da4a55c42ad8d52bbb9dce9d9c3ee", "7537c75c3baaeb31f2f7015d77c1d31008d56f510625dace1a6adac25af21b83"},
	{36034, 10221, "f133b5d91c6a7ce90d1cef6dbe357554fdaa8136bf892a2042d9b587fc161e9c", "3f5bba47d16009194af2b173410e63b32d926e238c2434a25283d1d9e454faa9"},
	{36034, 10221, "f133b5d91c6a7ce90d1cef6dbe357554fdaa8136bf892a2042d9b587fc161e9c", "3f5bba47d16009194af2b173410e63b32d926e238c2434a25283d1d9e454faa9"},
}

func readSwitchInputs(paths [3]string) ([3]Tape, map[string]string, error) {
	dir := filepath.Dir(paths[0])
	names := [3]string{"macro", "coinbase", "alpaca"}
	pins := switchExports
	if paths[0] == dir+"/macro-"+switchFixture[0].full+".json" {
		pins = switchFixture
	}
	for k, name := range names {
		if !stageDir.MatchString(dir) || paths[k] != dir+"/"+name+"-"+pins[k].full+".json" {
			return [3]Tape{}, nil, errStage
		}
	}
	fd, err := unix.Openat2(unix.AT_FDCWD, dir, &unix.OpenHow{Flags: unix.O_RDONLY | unix.O_DIRECTORY | unix.O_CLOEXEC, Resolve: unix.RESOLVE_NO_SYMLINKS})
	if err != nil {
		return [3]Tape{}, nil, errStage
	}
	defer func() { _ = unix.Close(fd) }()
	var st unix.Stat_t
	if unix.Fstat(fd, &st) != nil || int(st.Uid) != os.Geteuid() || st.Mode != unix.S_IFDIR|0700 {
		return [3]Tape{}, nil, errStage
	}
	var files [3]*os.File
	var data [3][]byte
	for k, pin := range pins {
		name := filepath.Base(paths[k])
		f, err := unix.Openat(fd, name, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
		if err != nil {
			return [3]Tape{}, nil, errStage
		}
		files[k] = os.NewFile(uintptr(f), name)
		defer func() { _ = files[k].Close() }()
		if unix.Fstat(f, &st) != nil || int(st.Uid) != os.Geteuid() || st.Mode != unix.S_IFREG|0600 || st.Nlink != 1 || st.Size != int64(pin.size) {
			return [3]Tape{}, nil, errStage
		}
		data[k] = make([]byte, pin.size)
		head := data[k][:pin.prefix]
		if _, err := io.ReadFull(files[k], head); err != nil || digest(head) != pin.header {
			return [3]Tape{}, nil, errCutoff
		}
	}
	var tapes [3]Tape
	hashes := map[string]string{}
	for k, pin := range pins {
		if _, err := io.ReadFull(files[k], data[k][pin.prefix:]); err != nil {
			return [3]Tape{}, nil, errStage
		}
		t, h, err := decodeTrainvalTape(data[k], &pin.full)
		if err != nil {
			return [3]Tape{}, nil, err
		}
		tapes[k], hashes[names[k]] = t, h
	}
	return tapes, hashes, nil
}

// ScreenETFHysteresis accepts only the three private authenticated exports
// or their fully synthetic equivalents. Validate every tape before scoring.
func ScreenETFHysteresis(etf, cb, ap string) (HysteresisReport, error) {
	tapes, pins, err := readSwitchInputs([3]string{etf, cb, ap})
	if err != nil {
		return HysteresisReport{}, err
	}
	synthetic := tapes[0].Source == "synthetic"
	e, err := parse(tapes[0], false)
	if err != nil {
		return HysteresisReport{}, err
	}
	s := coreStudy{e: e, sessions: tapes[0].Sessions, venues: map[string]panel{}}
	for k, name := range []string{"coinbase", "alpaca"} {
		c, err := parse(tapes[k+1], true)
		if err != nil {
			return HysteresisReport{}, err
		}
		c.volCap = true
		s.venues[name] = c
	}
	report := HysteresisReport{"gelt.batch39.etf-hysteresis.v1", "NOT_QUALIFIED", Route, true, synthetic, true, pins, slices.Clone(switchRules[:]), nil}
	plan := planDefense(s.e, s.sessions, cappedCore)
	bear, err := plan.bear(s.e, s.sessions)
	if err != nil {
		return HysteresisReport{}, err
	}
	first, _ := slices.BinarySearch(s.sessions, int64(bearStart))
	until, _ := slices.BinarySearch(s.sessions, int64(bearEnd))
	m := overlayMarket{e: s.e, first: first, dates: s.sessions[first:until], policy: pathPolicy{defense: &plan, window: 20}}
	if err := report.compare(m, "etf_only", bear.Tiers); err != nil {
		return HysteresisReport{}, err
	}
	m.first = -1
	m.dates = make([]int64, (end-start)/day)
	for i := range m.dates {
		m.dates[i] = start + int64(i)*day
	}
	for _, venue := range []string{"coinbase", "alpaca"} {
		m.c = s.venues[venue]
		m.policy.gate = btcSignedGate(m.c.rows["BTC/USD"])
		control, err := plan.combined(s.e, m.c, "invvol")
		if err != nil {
			return HysteresisReport{}, err
		}
		if err := report.compare(m, venue, control.Tiers); err != nil {
			return HysteresisReport{}, err
		}
	}
	return report, nil
}
