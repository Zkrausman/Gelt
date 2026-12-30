package barbell500

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"gelt/internal/money"
)

type candidateManifest struct {
	Schema         string  `json:"schema"`
	Candidate      string  `json:"candidate"`
	Split          string  `json:"split"`
	ETFVariant     string  `json:"etf_variant"`
	CryptoVariant  string  `json:"crypto_variant"`
	Allocator      string  `json:"allocator"`
	HardFloor      string  `json:"hard_floor_usd"`
	PeakDD         string  `json:"peak_dd_pct"`
	EnforceBreaker *bool   `json:"enforce_breaker"`
	Multipliers    []int   `json:"cost_multipliers"`
	ETFPin         *string `json:"etf_tape_sha256"`
	CryptoPin      *string `json:"crypto_tape_sha256"`
}

// ManifestReport retains the replay's exact decimals, including recurring
// quotients. Train+Val gates never confer qualification or routing authority.
type ManifestReport struct {
	Result
	Status         string              `json:"status"`
	Qualification  string              `json:"qualification"`
	Candidate      string              `json:"candidate"`
	Split          string              `json:"split"`
	EnforceBreaker bool                `json:"enforce_breaker"`
	CostProfile    string              `json:"cost_profile"`
	ManifestSHA256 string              `json:"manifest_sha256"`
	ETFSHA256      string              `json:"etf_tape_sha256"`
	CryptoSHA256   string              `json:"crypto_tape_sha256"`
	Gates          Gates               `json:"gates"`
	Years          []ManifestYear      `json:"years"`
	Bear           *bearStress         `json:"etf_only_2022,omitempty"`
	Monthly        []monthlyComparison `json:"monthly_comparisons,omitempty"`
}

type replayFunc func(Tape, Tape, Mode) (Result, error)

var manifestReplays = map[[3]string]replayFunc{
	{volTarget, "signedvar_volcap_55_20", "fixed_25bp"}:          defenseReplay(volTarget, "fixed_25bp"),
	{cappedCore, "signedvar_volcap_55_20", "invvol"}:             defenseReplay(cappedCore, "invvol"),
	{"macro6_120d", "signedvar_volcap_55_20", "invvol"}:          signedVariant(plan120d, "invvol", true),
	{"macro6_120d", "signedvar_volcap_55_20", "fixed_25bp"}:      signedVariant(plan120d, "fixed_25bp", true),
	{"macro6_lowvol_60", "signedvar_volcap_55_20", "invvol"}:     signedVariant(dailyLowVolPlan, "invvol", true),
	{"macro6_lowvol_60", "signedvar_volcap_55_20", "fixed_25bp"}: signedVariant(dailyLowVolPlan, "fixed_25bp", true),
	{"macro6_120d", "signedvar_55_20", "invvol"}:                 signedReplay(plan120d, "invvol"),
	{"macro6_120d", "signedvar_55_20", "fixed_25bp"}:             signedReplay(plan120d, "fixed_25bp"),
	{"macro6_lowvol_60", "signedvar_55_20", "invvol"}:            signedReplay(dailyLowVolPlan, "invvol"),
	{"macro6_lowvol_60", "signedvar_55_20", "fixed_25bp"}:        signedReplay(dailyLowVolPlan, "fixed_25bp"),
	{"macro6_120d", "volcap_55_20", "fixed_25bp"}:                ReplayWith120dVolCapFixed25bp,
	{"macro6_lowvol_60", "volcap_55_20", "fixed_25bp"}:           ReplayWithLowVolFixed25bp,
	{"macro6_monthmin_veto", "volcap_55_20", "fixed"}:            ReplayWithMonthMinFixed,
	{"macro6_monthmin_veto", "volcap_55_20", "invvol"}:           ReplayWithMonthMinInvVol,
	{"macro6_120d", "volcap_55_20", "invvol"}:                    ReplayWith120dVolCapInvVol,
	{"macro6_120d", "donchian_55_20", "invvol"}:                  ReplayWith120dDonchianInvVol,
	{"macro6_120d", "donchian_55_20", "fixed"}:                   ReplayWithMode,
	{"macro6_120d", "volcap_55_20", "fixed"}:                     ReplayWithVolCap,
	{"macro6_lowvol_60", "volcap_55_20", "fixed"}:                ReplayWithLowVol,
	{"macro6_lowvol_60", "volcap_55_20", "invvol"}:               ReplayWithInvVol,
	{"macro6_lowvol_60", "volcap_55_20", "spyscale"}:             ReplayWithSPYScale,
	{"macro6_trend200", "volcap_55_20", "fixed"}:                 ReplayWithTrend200Fixed,
	{"macro6_trend200", "volcap_55_20", "invvol"}:                ReplayWithTrend200InvVol,
	{"macro6_skew252_monthly", "volcap_55_20", "fixed"}:          ReplayWithSkew252Fixed,
	{"macro6_skew252_monthly", "volcap_55_20", "invvol"}:         ReplayWithSkew252InvVol,
}

var (
	fieldName   = regexp.MustCompile(`^[a-z0-9_]+$`)
	decimalText = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?$`)
	tapePin     = regexp.MustCompile(`^[0-9a-fA-F]{64}$`)
	errManifest = errors.New("invalid barbell candidate manifest")
	errCutoff   = errors.New("session outside trainval")
)

// encoding/json accepts case aliases, repeated keys and null scalars.
// Check both object levels before decoding so no later sessions array,
// symbol or split can replace an earlier one.
func checkObject(raw []byte, symbols bool) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := d.Token(); err != nil || tok != json.Delim('{') {
		return errors.New("expected JSON object")
	}
	seen := make(map[string]bool)
	for d.More() {
		tok, err := d.Token()
		key, ok := tok.(string)
		if err != nil || !ok || seen[key] || (!symbols && !fieldName.MatchString(key)) {
			return errors.New("ambiguous JSON key")
		}
		seen[key] = true
		var value json.RawMessage
		if err := d.Decode(&value); err != nil || bytes.Equal(value, []byte("null")) {
			return errors.New("invalid JSON field")
		}
		if !symbols && key == "bars" {
			if err := checkObject(value, true); err != nil {
				return err
			}
		}
	}
	_, err := d.Token()
	return err
}

func decodeObject(raw []byte, dst any) error {
	if !utf8.Valid(raw) || checkObject(raw, false) != nil {
		return errors.New("invalid JSON object")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(dst); err != nil || d.Decode(new(json.RawMessage)) != io.EOF {
		return errors.New("invalid JSON document")
	}
	return nil
}

func pinnedDecimal(text string, want money.Decimal) bool {
	if !decimalText.MatchString(text) {
		return false
	}
	got, err := money.Parse(text)
	return err == nil && got == want
}

func parseManifest(raw []byte) (candidateManifest, replayFunc, error) {
	m := candidateManifest{Split: "trainval"}
	if decodeObject(raw, &m) != nil || m.Schema != "gelt.barbell.candidate.v1" ||
		strings.TrimSpace(m.Candidate) == "" || m.Split != "trainval" || m.EnforceBreaker == nil ||
		!pinnedDecimal(m.HardFloor, money.Int(425)) || !pinnedDecimal(m.PeakDD, money.MustParse("0.15")) ||
		!slices.Equal(m.Multipliers, []int{1, 2, 3}) {
		return candidateManifest{}, nil, errManifest
	}
	for _, pin := range []*string{m.ETFPin, m.CryptoPin} {
		if pin != nil && !tapePin.MatchString(*pin) {
			return candidateManifest{}, nil, errManifest
		}
	}
	run := manifestReplays[[3]string{m.ETFVariant, m.CryptoVariant, m.Allocator}]
	if run == nil {
		return candidateManifest{}, nil, errors.New("unsupported manifest combination")
	}
	if m.defended() && !*m.EnforceBreaker {
		return candidateManifest{}, nil, errManifest
	}
	return m, run, nil
}

func (m candidateManifest) defended() bool {
	return m.ETFVariant == volTarget || m.ETFVariant == cappedCore
}

func digest(raw []byte) string {
	return fmt.Sprintf("%x", sha256.Sum256(raw))
}

func trainvalTape(path string, pin *string) (Tape, string, error) {
	raw, err := os.ReadFile(path) // #nosec G304 -- explicit offline tape path supplied by the operator.
	if err != nil {
		return Tape{}, "", errors.New("cannot read tape")
	}
	return decodeTrainvalTape(raw, pin)
}

func decodeTrainvalTape(raw []byte, pin *string) (Tape, string, error) {
	sum := digest(raw)
	if pin != nil && !strings.EqualFold(*pin, sum) {
		return Tape{}, "", errors.New("tape SHA-256 mismatch")
	}
	var tape Tape
	if err := decodeObject(raw, &tape); err != nil {
		return Tape{}, "", err
	}
	for _, ts := range tape.Sessions {
		if ts >= end {
			return Tape{}, "", errCutoff
		}
	}
	return tape, sum, nil
}

// EvaluateManifest validates the complete candidate before opening either
// tape. Each raw file is hashed and decoded from the same bytes.
func EvaluateManifest(raw []byte, etfPath, cryptoPath string) (ManifestReport, error) {
	m, run, err := parseManifest(raw)
	if err != nil {
		return ManifestReport{}, err
	}
	read := trainvalTape
	if m.defended() {
		if err := defensePaths(etfPath, cryptoPath); err != nil {
			return ManifestReport{}, err
		}
		read = stagedTape
	}
	etf, eHash, err := read(etfPath, m.ETFPin)
	if err != nil {
		return ManifestReport{}, fmt.Errorf("ETF: %w", err)
	}
	crypto, cHash, err := read(cryptoPath, m.CryptoPin)
	if err != nil {
		return ManifestReport{}, fmt.Errorf("crypto: %w", err)
	}
	var bear *bearStress
	if m.defended() {
		if !defenseInputs(etf, crypto, eHash, cHash, crypto.Source) {
			return ManifestReport{}, errInvalid
		}
		e, err := parse(etf, false)
		if err != nil {
			return ManifestReport{}, err
		}
		stress, err := planDefense(e, etf.Sessions, m.ETFVariant).bear(e, etf.Sessions)
		if err != nil {
			return ManifestReport{}, err
		}
		bear = &stress
	}
	mode := Audit
	if *m.EnforceBreaker {
		mode = EnforceBreaker
	}
	result, err := run(etf, crypto, mode)
	if err != nil {
		return ManifestReport{}, err
	}
	profile := "legacy_etf_5_5_crypto_15_25_bp"
	if m.Allocator == "invvol" || m.Allocator == "fixed_25bp" {
		profile = "batch23_etf_5_5_crypto_25_25_bp"
	}
	var monthly []monthlyComparison
	if m.ETFVariant == "macro6_skew252_monthly" {
		monthly, err = skewComparisons(etf, crypto, mode, m.Allocator == "invvol")
		if err != nil {
			return ManifestReport{}, err
		}
	}
	years, err := manifestYears(m, etf, crypto, mode, result.Runs)
	if err != nil {
		return ManifestReport{}, fmt.Errorf("calendar years: %w", err)
	}
	var tiers [3]QualificationRun
	for i, r := range result.Runs {
		tiers[i] = QualificationRun{
			Net: r.Final.Quo(money.Int(500)).Sub(one), MaxDD: r.MaxDD,
			Hard: r.Hard, Peak: r.Peak, Halted: r.Halted, Dust: r.Dust,
		}
	}
	gates := strictGates(tiers)
	if bear != nil {
		gates.Passed = gates.Passed && bear.Passed
	}
	status := "EVALUATED"
	if !gates.Passed {
		status = "FAIL"
	}
	return ManifestReport{
		Result: result, Status: status, Qualification: "NOT_QUALIFIED",
		Candidate: m.Candidate, Split: m.Split, EnforceBreaker: *m.EnforceBreaker,
		CostProfile: profile, ManifestSHA256: digest(raw), ETFSHA256: eHash, CryptoSHA256: cHash,
		Gates: gates, Bear: bear, Monthly: monthly, Years: years,
	}, nil
}

// ManifestYear reports account fractions, never annualized. Opening is
// the previous UTC day's post-cost mark (initial cash for the first slice).
type ManifestYear struct {
	Stress  int64         `json:"stress"`
	Year    int           `json:"year"`
	Opening money.Decimal `json:"opening_equity"`
	Closing money.Decimal `json:"closing_equity"`
	Net     money.Decimal `json:"net_return"`
	MaxDD   money.Decimal `json:"max_dd"`
	Trips   int           `json:"breaker_trips"`
}

// Only the local high resets in January. The account high, holdings,
// sizing history and breaker latch continue across the boundary.
func calendarYears(marks []money.Decimal, run Run) ([]ManifestYear, error) {
	if len(marks) != (end-start)/day {
		return nil, errInvalid
	}
	trips := make(map[string]bool)
	for _, dates := range [][]string{run.Hard, run.Peak} {
		for _, date := range dates {
			trips[date] = true
		}
	}
	previous := money.Int(500)
	high := previous
	var years []ManifestYear
	for i, mark := range marks {
		if !mark.Valid() || mark.Sign() <= 0 {
			return nil, errInvalid
		}
		date := time.Unix(start+int64(i)*day, 0).UTC()
		if len(years) == 0 || years[len(years)-1].Year != date.Year() {
			years = append(years, ManifestYear{Stress: run.Stress, Year: date.Year(), Opening: previous})
			high = previous
		}
		y := &years[len(years)-1]
		if mark.Cmp(high) > 0 {
			high = mark
		}
		if dd := one.Sub(mark.Quo(high)); dd.Cmp(y.MaxDD) > 0 {
			y.MaxDD = dd
		}
		if key := date.Format(time.DateOnly); trips[key] {
			y.Trips++
			delete(trips, key)
		}
		y.Closing, previous = mark, mark
	}
	equity := money.Int(500)
	for i := range years {
		y := &years[i]
		y.Net = y.Closing.Quo(y.Opening).Sub(one)
		if !y.Net.Valid() || !y.MaxDD.Valid() || y.MaxDD.Cmp(run.MaxDD) > 0 {
			return nil, errInvalid
		}
		equity = equity.Mul(one.Add(y.Net))
	}
	if len(trips) != 0 || equity != run.Final || len(years) != 3 {
		return nil, errInvalid
	}
	return years, nil
}

// The canonical replay retains totals only. Observe a second continuous
// path with the same native books, signals and audit. Refuse to publish
// any slices unless all accounting and breaker outputs reconcile exactly.
func manifestYears(m candidateManifest, etf, crypto Tape, mode Mode, runs []Run) ([]ManifestYear, error) {
	e, err := parse(etf, false)
	if err != nil {
		return nil, err
	}
	c, err := parse(crypto, true)
	if err != nil {
		return nil, err
	}
	c.volCap = m.CryptoVariant == "volcap_55_20" || m.CryptoVariant == "signedvar_volcap_55_20"
	var plan []string
	var scaled []spyDecision
	policy := pathPolicy{window: 20}
	switch {
	case m.defended():
		d := planDefense(e, etf.Sessions, m.ETFVariant)
		policy.defense, plan = &d, d.symbols
	case m.Allocator == "spyscale":
		scaled = spyPlan(e)
	case m.ETFVariant == "macro6_120d":
		plan = plan120d(e, etf.Sessions)
	case m.ETFVariant == "macro6_skew252_monthly":
		plan = monthlyPlan(e, etf.Sessions, start, end-day, skew252Winner)
	case m.ETFVariant == "macro6_monthmin_veto":
		plan, _, _ = monthMinPlan(e, etf.Sessions)
	case m.ETFVariant == "macro6_lowvol_60":
		plan = dailyLowVolPlan(e, etf.Sessions)
	case m.ETFVariant == "macro6_trend200":
		plan = make([]string, len(etf.Sessions))
		for _, i := range e.index {
			plan[i] = trend200Winner(e, i)
		}
	default:
		return nil, errInvalid
	}
	if m.CryptoVariant == "signedvar_55_20" || m.CryptoVariant == "signedvar_volcap_55_20" {
		policy.gate = btcSignedGate(c.rows["BTC/USD"])
	}
	var years []ManifestYear
	for i, run := range runs {
		if run.Stress != int64(i+1) {
			return nil, errInvalid
		}
		marks, got, err := policy.path(e, c, plan, scaled, m.Allocator, mode, run.Stress)
		if err != nil || got.Sides != run.Sides || got.Switches != run.Switches || got.Fees != run.Fees ||
			got.Final != run.Final || got.MaxDD != run.MaxDD || got.Halted != run.Halted || got.Dust != run.Dust ||
			!slices.Equal(got.Hard, run.Hard) || !slices.Equal(got.Peak, run.Peak) || !maps.Equal(got.Flattened, run.Flattened) {
			return nil, errInvalid
		}
		part, err := calendarYears(marks, run)
		if err != nil {
			return nil, err
		}
		years = append(years, part...)
	}
	if len(years) != 9 {
		return nil, errInvalid
	}
	return years, nil
}

// Sizing uses only prior completed equal-book marks. The control's
// breakout state is independent of fills and of the traded book.
type manifestControl struct {
	books  invBooks
	marks  [2][]money.Decimal
	signal string
	limits invLimits
}

func (ctrl *manifestControl) step(index [2]int, etf string, atHigh bool, policy pathPolicy) (bool, error) {
	resize := index[0] >= 0 && len(ctrl.marks[0]) > policy.window && atHigh
	if resize {
		ctrl.limits = invSplit(policy.variance(ctrl.marks[0]), policy.variance(ctrl.marks[1]))
		if policy.defense != nil && policy.defense.variant == cappedCore && ctrl.limits[0].Cmp(capUSD) > 0 {
			// Keep the excess idle. Never increase the crypto allocation.
			ctrl.limits[0] = capUSD
		}
	}
	ctrl.signal = policy.choose(ctrl.books[1].panel, index[1], ctrl.signal)
	err := ctrl.books.execute(index, [2]string{etf, ctrl.signal}, invLimits{capUSD, capUSD}, false)
	if err != nil {
		return false, err
	}
	for k, b := range ctrl.books {
		ctrl.marks[k] = append(ctrl.marks[k], b.mark)
	}
	return resize, nil
}

func manifestPath(e, c panel, plan []string, scaled []spyDecision, allocator string, mode Mode, stress int64) ([]money.Decimal, Run, error) {
	return pathPolicy{window: 20}.path(e, c, plan, scaled, allocator, mode, stress)
}

// Fixed-cap crypto P&L isolates the filter from allocation transfers.
// Keep the year-end open mark, including any position still held.
type signedTrace struct {
	Eligible int           `json:"eligible_opens"`
	Allowed  int           `json:"permitted_opens"`
	Vetoes   []string      `json:"blocked_quiet_breakouts"`
	Events   []signedEvent `json:"events"`
	Closing  money.Decimal `json:"crypto_closing_usd"`
	Fees     money.Decimal `json:"crypto_fees_usd"`
	Account  ManifestYear  `json:"account"`
}

type signedEvent struct {
	Date   string        `json:"date"`
	Symbol string        `json:"symbol"`
	Reason string        `json:"reason"`
	Mark   money.Decimal `json:"crypto_mark_usd"`
}

func (t *signedTrace) observe(ts int64, i int, old string, b *sleeve, gate []bool, flat bool) {
	at := time.Unix(ts, 0).UTC()
	if at.Year() != 2023 {
		return
	}
	t.Closing, t.Fees = b.mark, b.fees
	allowed := gate == nil || gate[i]
	if !flat && i >= 56 {
		t.Eligible++
		if allowed {
			t.Allowed++
		} else if old == "" {
			quietOnly := b.panel
			quietOnly.volCap = true
			if s := quietOnly.choose(i, ""); s != "" {
				t.Vetoes = append(t.Vetoes, at.Format(time.DateOnly)+" "+s)
			}
		}
	}
	if old == b.held {
		return
	}
	event := signedEvent{at.Format(time.DateOnly), b.held, "entry", b.mark}
	if old != "" {
		event.Symbol, event.Reason = old, "breakout_exit"
		if flat {
			event.Reason = "breaker_exit"
		} else if !allowed && b.choose(i, old) == old {
			event.Reason = "gate_exit"
		}
	}
	t.Events = append(t.Events, event)
}

type pathPolicy struct {
	defense  *defensePlan
	exposure *exposure
	window   int
	gate     []bool       // nil keeps the original breakout rules
	trace    *signedTrace // optional fixed-book diagnostics, never used for sizing
}

// The common variance denominator cancels in invSplit. Never consult
// today's open mark when estimating dispersion of the equal-budget books.
func (p pathPolicy) variance(marks []money.Decimal) money.Decimal {
	if p.window == 20 {
		return invVariance(marks)
	}
	rows := marks[len(marks)-p.window-1:]
	var sum, squares money.Decimal
	for i, value := range rows[1:] {
		if value != rows[i] {
			r := value.Quo(rows[i]).Sub(one)
			sum = sum.Add(r)
			squares = squares.Add(r.Mul(r))
		}
	}
	return money.Int(int64(p.window)).Mul(squares).Sub(sum.Mul(sum))
}

func (p pathPolicy) choose(c panel, i int, held string) string {
	if p.gate != nil && !p.gate[i] {
		return ""
	}
	return c.choose(i, held)
}

func (p pathPolicy) path(e, c panel, plan []string, scaled []spyDecision, allocator string, mode Mode, stress int64) ([]money.Decimal, Run, error) {
	books := invBooks{book(e, stress), book(c, stress)}
	ctrl := manifestControl{limits: invLimits{capUSD, capUSD}}
	inverse := allocator == "invvol"
	if inverse || allocator == "fixed_25bp" {
		books = invPair(e, c, stress)
	}
	if inverse {
		ctrl.books = invPair(e, c, stress)
	}
	left := spyFund{sleeve: books[0], divisor: 1}
	a := audit{Run: Run{Stress: stress, Hard: []string{}, Peak: []string{}}}
	marks := make([]money.Decimal, 0, (end-start)/day)
	for ts := int64(start); ts < end; ts += day {
		j, session := e.index[ts]
		if !session {
			j = -1
		}
		index := [2]int{j, c.index[ts]}
		old := [2]string{left.held, books[1].held}
		flat := a.Halted || ts == end-day
		if scaled != nil {
			if session {
				d := scaled[j]
				if flat {
					d.symbol = ""
				}
				if err := left.rebalance(j, d, capUSD); err != nil {
					return nil, Run{}, err
				}
			}
			if err := books[1].step(ts, a.Halted); err != nil {
				return nil, Run{}, err
			}
		} else {
			var targets [2]string
			var resize bool
			if !flat {
				if session {
					targets[0] = plan[j]
				}
				targets[1] = p.choose(c, index[1], old[1])
				if inverse {
					atHigh := a.Final == a.high && books.equity(index).Cmp(a.high) >= 0
					var err error
					resize, err = ctrl.step(index, targets[0], atHigh, p)
					if err != nil {
						return nil, Run{}, err
					}
				}
			}
			if err := p.execute(books, index, targets, ctrl.limits, resize, flat); err != nil {
				return nil, Run{}, err
			}
		}
		if p.trace != nil {
			p.trace.observe(ts, index[1], old[1], books[1], p.gate, flat)
		}
		if a.Halted {
			for k, b := range books {
				if old[k] != "" && b.held == "" {
					if a.Flattened == nil {
						a.Flattened = make(map[string]string)
					}
					a.Flattened[old[k]] = time.Unix(ts, 0).UTC().Format(time.DateOnly)
				}
			}
		}
		if err := a.record(ts, books.equity(index)); err != nil {
			return nil, Run{}, err
		}
		marks = append(marks, a.Final)
		if mode == EnforceBreaker && (a.hard || a.peak) {
			a.Halted = true
		}
	}
	for k, b := range books {
		if b.held != "" || !b.units.IsZero() || b.mark != b.cash || allocator == "fixed_25bp" && (k == 1 || p.defense == nil || p.defense.variant != volTarget) && b.sides%2 != 0 {
			return nil, Run{}, errInvalid
		}
		a.Sides[k], a.Switches[k], a.Fees[k] = b.sides, b.switches, b.fees
	}
	return marks, a.Run, nil
}
