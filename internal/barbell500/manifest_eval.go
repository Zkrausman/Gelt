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
	Monthly        []monthlyComparison `json:"monthly_comparisons,omitempty"`
}

type replayFunc func(Tape, Tape, Mode) (Result, error)

var manifestReplays = map[[3]string]replayFunc{
	{"macro6_120d", "volcap_55_20", "invvol"}:            ReplayWith120dVolCapInvVol,
	{"macro6_120d", "donchian_55_20", "invvol"}:          ReplayWith120dDonchianInvVol,
	{"macro6_120d", "donchian_55_20", "fixed"}:           ReplayWithMode,
	{"macro6_120d", "volcap_55_20", "fixed"}:             ReplayWithVolCap,
	{"macro6_lowvol_60", "volcap_55_20", "fixed"}:        ReplayWithLowVol,
	{"macro6_lowvol_60", "volcap_55_20", "invvol"}:       ReplayWithInvVol,
	{"macro6_lowvol_60", "volcap_55_20", "spyscale"}:     ReplayWithSPYScale,
	{"macro6_trend200", "volcap_55_20", "fixed"}:         ReplayWithTrend200Fixed,
	{"macro6_trend200", "volcap_55_20", "invvol"}:        ReplayWithTrend200InvVol,
	{"macro6_skew252_monthly", "volcap_55_20", "fixed"}:  ReplayWithSkew252Fixed,
	{"macro6_skew252_monthly", "volcap_55_20", "invvol"}: ReplayWithSkew252InvVol,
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
	return m, run, nil
}

func digest(raw []byte) string {
	return fmt.Sprintf("%x", sha256.Sum256(raw))
}

func trainvalTape(path string, pin *string) (Tape, string, error) {
	raw, err := os.ReadFile(path) // #nosec G304 -- explicit offline tape path supplied by the operator.
	if err != nil {
		return Tape{}, "", errors.New("cannot read tape")
	}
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
	etf, eHash, err := trainvalTape(etfPath, m.ETFPin)
	if err != nil {
		return ManifestReport{}, fmt.Errorf("ETF: %w", err)
	}
	crypto, cHash, err := trainvalTape(cryptoPath, m.CryptoPin)
	if err != nil {
		return ManifestReport{}, fmt.Errorf("crypto: %w", err)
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
	if m.Allocator == "invvol" {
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
	status := "EVALUATED"
	if !gates.Passed {
		status = "FAIL"
	}
	return ManifestReport{
		Result: result, Status: status, Qualification: "NOT_QUALIFIED",
		Candidate: m.Candidate, Split: m.Split, EnforceBreaker: *m.EnforceBreaker,
		CostProfile: profile, ManifestSHA256: digest(raw), ETFSHA256: eHash, CryptoSHA256: cHash,
		Gates: gates, Monthly: monthly, Years: years,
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
	c.volCap = m.CryptoVariant == "volcap_55_20"
	var plan []string
	var scaled []spyDecision
	switch {
	case m.Allocator == "spyscale":
		scaled = spyPlan(e)
	case m.ETFVariant == "macro6_120d":
		plan = plan120d(e, etf.Sessions)
	case m.ETFVariant == "macro6_skew252_monthly":
		plan = monthlyPlan(e, etf.Sessions, start, end-day, skew252Winner)
	case m.ETFVariant == "macro6_lowvol_60" || m.ETFVariant == "macro6_trend200":
		pick := lowVolWinner
		if m.ETFVariant == "macro6_trend200" {
			pick = trend200Winner
		}
		plan = make([]string, len(etf.Sessions))
		for _, i := range e.index {
			plan[i] = pick(e, i)
		}
	default:
		return nil, errInvalid
	}
	var years []ManifestYear
	for i, run := range runs {
		if run.Stress != int64(i+1) {
			return nil, errInvalid
		}
		marks, err := manifestMarks(e, c, plan, scaled, m.Allocator == "invvol", mode, run)
		if err != nil {
			return nil, err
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

func (ctrl *manifestControl) step(index [2]int, etf string, atHigh bool) (bool, error) {
	resize := index[0] >= 0 && len(ctrl.marks[0]) >= 21 && atHigh
	if resize {
		ctrl.limits = invSplit(invVariance(ctrl.marks[0]), invVariance(ctrl.marks[1]))
	}
	ctrl.signal = ctrl.books[1].choose(index[1], ctrl.signal)
	err := ctrl.books.execute(index, [2]string{etf, ctrl.signal}, invLimits{capUSD, capUSD}, false)
	if err != nil {
		return false, err
	}
	for k, b := range ctrl.books {
		ctrl.marks[k] = append(ctrl.marks[k], b.mark)
	}
	return resize, nil
}

func manifestMarks(e, c panel, plan []string, scaled []spyDecision, inverse bool, mode Mode, want Run) ([]money.Decimal, error) {
	books := invBooks{book(e, want.Stress), book(c, want.Stress)}
	ctrl := manifestControl{limits: invLimits{capUSD, capUSD}}
	if inverse {
		books, ctrl.books = invPair(e, c, want.Stress), invPair(e, c, want.Stress)
	}
	left := spyFund{sleeve: books[0], divisor: 1}
	var a audit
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
					return nil, err
				}
			}
			if err := books[1].step(ts, a.Halted); err != nil {
				return nil, err
			}
		} else {
			var targets [2]string
			var resize bool
			if !flat {
				if session {
					targets[0] = plan[j]
				}
				targets[1] = c.choose(index[1], old[1])
				if inverse {
					atHigh := a.Final == a.high && books.equity(index).Cmp(a.high) >= 0
					var err error
					resize, err = ctrl.step(index, targets[0], atHigh)
					if err != nil {
						return nil, err
					}
				}
			}
			if err := books.execute(index, targets, ctrl.limits, resize); err != nil {
				return nil, err
			}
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
			return nil, err
		}
		marks = append(marks, a.Final)
		if mode == EnforceBreaker && (a.hard || a.peak) {
			a.Halted = true
		}
	}
	for k, b := range books {
		if b.held != "" || !b.units.IsZero() || b.mark != b.cash || b.sides != want.Sides[k] ||
			b.switches != want.Switches[k] || b.fees != want.Fees[k] {
			return nil, errInvalid
		}
	}
	if a.Final != want.Final || a.MaxDD != want.MaxDD || a.Halted != want.Halted || a.Dust != want.Dust ||
		!slices.Equal(a.Hard, want.Hard) || !slices.Equal(a.Peak, want.Peak) || !maps.Equal(a.Flattened, want.Flattened) {
		return nil, errInvalid
	}
	return marks, nil
}
