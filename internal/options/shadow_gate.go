package options

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"gelt/internal/etfshadow"
	"gelt/internal/money"
)

type ShadowGateReport struct {
	StressLocks
	Schema      string         `json:"schema"`
	Verdict     string         `json:"verdict"`
	Reasons     []string       `json:"reasons"`
	Bound       bool           `json:"capture_cohort_bound"`
	InputSHA256 string         `json:"input_sha256,omitempty"`
	Roots       []GateRoot     `json:"roots"`
	Natural     *GateCrossing  `json:"natural_crossing"`
	Stress      []GateCrossing `json:"stress_crossings,omitempty"`
	Calibration []GateCell     `json:"pooled_calibration,omitempty"`
}

type GateRoot struct {
	Root    string        `json:"root"`
	Verdict string        `json:"verdict"`
	Natural *GateCrossing `json:"natural_crossing"`
	Missed  []string      `json:"missed_exit_sources,omitempty"`
}

// Counts refer to indicative pairs in one scenario. Never add the same
// position across stress tiers, calibration cells or the original ledger.
type GateCrossing struct {
	Due      int            `json:"scheduled"`
	Closed   int            `json:"closed"`
	Survival *money.Decimal `json:"quote_survival"`
}

type GateCell struct {
	Filter *money.Decimal `json:"filter_survival"`
	GateCrossing
}

func crossing(due, closed int) GateCrossing {
	return GateCrossing{due, closed, survivalRatio(closed, due)}
}

func newShadowGate() ShadowGateReport {
	r := ShadowGateReport{Schema: "gelt.options.shadow_gate.v1",
		StressLocks: StressLocks{"NOT_QUALIFIED", "ROUTE_SHADOW_ONLY", true, "2500.00", "0.00"},
		Verdict:     "HOLD", Reasons: []string{"per_root_fills_unproven", "fill_denominators_unproven", "minimum_closed_trades_unset", "fill_rate_floor_unset"}}
	for _, root := range []string{"IBIT", "QQQ", "SPY"} {
		r.Roots = append(r.Roots, GateRoot{Root: root, Verdict: "HOLD"})
	}
	return r
}

// Compare with the producer's typed re-encoding. Missing fields (including
// false-valued booleans) cannot be treated as explicit safety violations.
type gateWire struct {
	incomplete bool
	breach     bool
}

func (w *gateWire) decode(raw []byte, target any) error {
	if len(raw) > 8<<20 || !utf8.Valid(raw) || json.Unmarshal(raw, target) != nil {
		return errFixture
	}
	canonical, err := json.Marshal(target)
	if err != nil {
		return errFixture
	}
	var shape any
	d := json.NewDecoder(bytes.NewReader(canonical))
	d.UseNumber()
	if d.Decode(&shape) != nil {
		return errFixture
	}
	d = json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	return w.match(d, shape, "")
}

func (w *gateWire) match(d *json.Decoder, shape any, key string) error {
	token, err := d.Token()
	if err != nil {
		return errFixture
	}
	if token == nil && shape != nil {
		w.incomplete = true
		return nil
	}
	switch expected := shape.(type) {
	case map[string]any:
		if token != json.Delim('{') {
			return errFixture
		}
		for d.More() {
			k, err := d.Token()
			name, ok := k.(string)
			child, exists := expected[name]
			if key == "spots" && name != "IBIT" && name != "QQQ" && name != "SPY" {
				return errFixture
			}
			if err != nil || !ok || !exists || w.match(d, child, name) != nil {
				return errFixture
			}
			delete(expected, name)
		}
		w.incomplete = w.incomplete || len(expected) > 0
	case []any:
		if token != json.Delim('[') {
			return errFixture
		}
		i := 0
		for d.More() {
			if i >= len(expected) || w.match(d, expected[i], "") != nil {
				return errFixture
			}
			i++
		}
		w.incomplete = w.incomplete || i != len(expected)
	default:
		if token != shape {
			return errFixture
		}
		if key == "tier3_locked" && token != true || key == "route" && token != "ROUTE_SHADOW_ONLY" ||
			key == "options_live_unlock_usd" && token != "2500.00" || key == "live_allocated" && token != "0.00" {
			w.breach = true
		}
		return nil
	}
	_, err = d.Token()
	return err
}

// EvaluateShadowGate consumes frozen receipts only. None supplies an
// executable fill denominator or a promotion policy.
func EvaluateShadowGate(ledger, stress, calibration []byte) (ShadowGateReport, error) {
	var l ForwardLedger
	var s StressReport
	var c LiquidityReport
	var wire gateWire
	if wire.decode(ledger, &l) != nil || wire.decode(stress, &s) != nil || wire.decode(calibration, &c) != nil {
		return ShadowGateReport{}, errFixture
	}
	r := newShadowGate()
	switch {
	case wire.breach:
		r.Verdict = "DEMOTE"
		r.Reasons = append(r.Reasons, "safety_lock_breach")
		for i := range r.Roots {
			r.Roots[i].Verdict = r.Verdict
		}
	case wire.incomplete:
		r.Reasons = append(r.Reasons, "incomplete_receipts")
	case !gateBound(l, s, c):
		r.Reasons = append(r.Reasons, "capture_cohort_unproven")
	default:
		r.Bound, r.InputSHA256 = true, l.InputSHA256
		if !r.diagnostics(l, s, c) {
			r = newShadowGate()
			r.Bound, r.InputSHA256 = true, l.InputSHA256
			r.Reasons = append(r.Reasons, "inconsistent_diagnostics")
		}
	}
	return r, nil
}

func gateBound(l ForwardLedger, s StressReport, c LiquidityReport) bool {
	n := len(l.Sessions)
	if n < 2 || n > 256 || s.Sessions != n || c.Sessions != n || l.CloseDTE < 2 || l.CloseDTE >= 45 ||
		s.CloseDTE != l.CloseDTE || c.CloseDTE != l.CloseDTE || l.InitialCash.Sign() <= 0 || l.Fee.Sign() < 0 ||
		s.Cash != l.InitialCash || c.Cash != s.Cash || s.Fee != l.Fee || c.Fee != s.Fee || !maps.Equal(s.Spots, c.Spots) ||
		l.Feed != "indicative" || s.Feed != l.Feed || c.Feed != l.Feed || l.Status != "NOT_QUALIFIED" ||
		s.Status != l.Status || c.Status != l.Status || s.FirstAt != l.Sessions[0].At || c.FirstAt != s.FirstAt ||
		s.LastAt != l.Sessions[n-1].At || c.LastAt != s.LastAt {
		return false
	}
	h := sha256.New()
	seen := map[string]bool{}
	var days []Snapshot
	for _, d := range l.Sessions {
		if _, err := hex.DecodeString(d.SHA256); err != nil || len(d.SHA256) != 64 || d.SHA256 != strings.ToLower(d.SHA256) ||
			seen[d.SHA256] || d.At.Location() != time.UTC {
			return false
		}
		seen[d.SHA256] = true
		days = append(days, Snapshot{At: d.At})
		if _, err := fmt.Fprintf(h, "%s.json=%s\n", d.SHA256, d.At.Format(time.RFC3339Nano)); err != nil {
			return false
		}
	}
	return ConsecutiveSnapshotSessions(days) && hex.EncodeToString(h.Sum(nil)) == l.InputSHA256 &&
		s.InputSHA256 == l.InputSHA256 && c.InputSHA256 == l.InputSHA256
}

type gateTape struct {
	ledger   ForwardLedger
	spots    map[string]money.Decimal
	calendar []time.Time
}

func (g gateTape) contract(root, long, short string) (time.Time, time.Time, bool) {
	a, ae := ParseOCC(long)
	b, be := ParseOCC(short)
	at := g.ledger.Sessions[0].At
	_, we := a.width(b, g.spots[root])
	if ae != nil || be != nil || we != nil || a.Root != root || g.spots[root].Sign() <= 0 ||
		strings.Contains(long+short, " ") || !entryExpiry(a.Expiry, at) {
		return time.Time{}, time.Time{}, false
	}
	target := a.Expiry.AddDate(0, 0, -g.ledger.CloseDTE)
	i, _ := slices.BinarySearchFunc(g.calendar, target.AddDate(0, 0, 1), time.Time.Compare)
	if i == 0 || target.After(g.calendar[len(g.calendar)-1]) {
		return time.Time{}, time.Time{}, false
	}
	due := g.calendar[i-1].Truncate(24 * time.Hour)
	return a.Expiry, due, due.After(at)
}

func gateDTE(expiry, at time.Time) int {
	return int(expiry.Sub(at.Truncate(24*time.Hour)) / (24 * time.Hour))
}

func positivePair(a, b *money.Decimal) bool {
	return a != nil && b != nil && a.Sign() > 0 && b.Sign() > 0
}

// Reconstruct the one-entry cohort without assuming an exit at tape end.
func (g gateTape) ledgerRolls() (map[string]*StressRoll, bool) {
	rolls := map[string]*StressRoll{}
	for i, day := range g.ledger.Sessions {
		seen := map[string]bool{}
		for _, e := range day.Events {
			expiry, due, ok := g.contract(e.Root, e.Long, e.Short)
			if !ok || seen[e.Root] || e.Action != "UNRESOLVED_HOLD" && (e.Unrealized == nil || e.Reason != "") || e.DTE != gateDTE(expiry, day.At) {
				return nil, false
			}
			seen[e.Root] = true
			if i == 0 {
				if e.Action != "OPEN" {
					return nil, false
				}
				rolls[e.Root] = &StressRoll{Root: e.Root, Long: e.Long, Short: e.Short, EntryAsk: e.LongPrice,
					EntryBid: e.ShortPrice, State: "OPEN", Scheduled: due.Format(time.DateOnly)}
				continue
			}
			p := rolls[e.Root]
			if p == nil || p.State != "OPEN" || p.Long != e.Long || p.Short != e.Short {
				return nil, false
			}
			switch e.Action {
			case "UNRESOLVED_HOLD":
				if e.LongPrice != nil || e.ShortPrice != nil || e.Unrealized != nil {
					return nil, false
				}
				p.State, p.HeldAt, p.Reason = e.Action, &day.At, e.Reason
			case "CLOSE":
				p.State, p.ClosedAt, p.CloseDTE, p.ExitBid, p.ExitAsk = "CLOSED", &day.At, &e.DTE, e.LongPrice, e.ShortPrice
			case "MARK":
				if !day.At.Before(due) || !positivePair(e.LongPrice, e.ShortPrice) {
					return nil, false
				}
			default:
				return nil, false
			}
		}
		for root, p := range rolls {
			if p.State == "OPEN" && !seen[root] {
				return nil, false
			}
		}
	}
	return rolls, len(rolls) > 0
}

type gateCounts struct{ open, closed, held, due, flat, wide, budget int }

func (g gateTape) inspect(p StressRoll, counts *gateCounts) (GateCrossing, bool) {
	expiry, due, ok := g.contract(p.Root, p.Long, p.Short)
	days := g.ledger.Sessions
	if !ok || p.Scheduled != due.Format(time.DateOnly) || !positivePair(p.EntryAsk, p.EntryBid) ||
		p.EntryAsk.Cmp(*p.EntryBid) <= 0 {
		return GateCrossing{}, false
	}
	long, _ := ParseOCC(p.Long)
	short, _ := ParseOCC(p.Short)
	width := long.Strike.Sub(short.Strike).Abs()
	if p.EntryAsk.Sub(*p.EntryBid).Cmp(width) >= 0 || p.GapSessions < 0 || p.GapSessions >= len(days) {
		return GateCrossing{}, false
	}
	reached := !days[len(days)-1].At.Before(due)
	if reached {
		counts.due++
	}
	atSession := func(at *time.Time) bool {
		return at != nil && slices.ContainsFunc(days[1:], func(day ForwardDay) bool { return at.Location() == time.UTC && day.At.Equal(*at) })
	}
	if p.State == "CLOSED" {
		if !atSession(p.ClosedAt) || p.CloseDTE == nil || *p.CloseDTE != gateDTE(expiry, *p.ClosedAt) ||
			p.ClosedAt.Truncate(24*time.Hour) != due || p.HeldAt != nil || p.Reason != "" || !positivePair(p.ExitBid, p.ExitAsk) ||
			p.ExitBid.Sub(*p.ExitAsk).Cmp(width) > 0 || p.GapSessions != 0 {
			return GateCrossing{}, false
		}
		counts.closed++
		if *p.CloseDTE == 2 {
			counts.flat++
		}
		return crossing(1, 1), true
	}
	if p.ClosedAt != nil || p.CloseDTE != nil || p.ExitBid != nil || p.ExitAsk != nil {
		return GateCrossing{}, false
	}
	counts.open++
	if p.State == "UNRESOLVED_HOLD" {
		switch p.Reason {
		case "long_missing", "short_missing", "long_invalid_quote", "short_invalid_quote", "long_stale", "short_stale",
			"invalid_vertical", "nonpositive_widened_bid", "insufficient_close_cash":
		default:
			return GateCrossing{}, false
		}
		if !atSession(p.HeldAt) || p.HeldAt.Truncate(24*time.Hour).After(due) {
			return GateCrossing{}, false
		}
		counts.held++
		if reached {
			return crossing(1, 0), true
		}
		return GateCrossing{}, true
	}
	return GateCrossing{}, p.State == "OPEN" && !reached && p.HeldAt == nil && p.Reason == ""
}

func (r *ShadowGateReport) record(root, source string, x GateCrossing) {
	for i := range r.Roots {
		row := &r.Roots[i]
		if row.Root != root {
			continue
		}
		if source == "ledger" {
			row.Natural = &x
		}
		if x.Closed < x.Due {
			row.Missed = append(row.Missed, source)
			row.Verdict, r.Verdict = "DEMOTE", "DEMOTE"
		}
	}
}

func (r *ShadowGateReport) diagnostics(l ForwardLedger, s StressReport, c LiquidityReport) bool {
	calendar, err := etfshadow.Sessions(time.Date(2027, 12, 31, 23, 59, 59, 0, time.UTC))
	if err != nil {
		return false
	}
	g := gateTape{l, s.Spots, calendar}
	rolls, ok := g.ledgerRolls()
	if !ok || !slices.Equal(l.Skipped, s.Skipped) || s.LedgerHolds != l.Unresolved {
		return false
	}
	var totals gateCounts
	var skipped []string
	for _, root := range slices.Sorted(maps.Keys(s.Spots)) {
		if (root != "SPY" && root != "IBIT" && root != "QQQ") || s.Spots[root].Sign() <= 0 {
			return false
		}
		p := rolls[root]
		if p == nil {
			skipped = append(skipped, root)
			continue
		}
		x, ok := g.inspect(*p, &totals)
		if !ok {
			return false
		}
		r.record(root, "ledger", x)
	}
	if !slices.Equal(skipped, l.Skipped) || totals.open != l.Open || totals.closed != l.Closed ||
		totals.held != l.Unresolved || totals.flat != l.FlattenedAtDTE2 ||
		l.Reconciliation != "RECONCILED" && l.Unresolved == 0 || l.Reconciliation != "UNRESOLVED_HOLD" && l.Unresolved != 0 {
		return false
	}
	x := crossing(totals.due, totals.closed)
	r.Natural = &x
	for i, t := range s.Tiers {
		var count gateCounts
		if t.Status != l.Status || t.Multiplier != money.Int(int64(i+2)).Quo(money.Int(2)) || len(t.Rolls) != len(rolls) {
			return false
		}
		seen := map[string]bool{}
		for _, p := range t.Rolls {
			base := rolls[p.Root]
			if base == nil || seen[p.Root] || base.Long != p.Long || base.Short != p.Short {
				return false
			}
			seen[p.Root] = true
			if p.State == "SKIPPED_WIDE" || p.State == "SKIPPED_BUDGET" {
				if p != (StressRoll{Root: p.Root, Long: p.Long, Short: p.Short, State: p.State, Reason: p.Reason}) {
					return false
				}
				if p.State == "SKIPPED_WIDE" {
					if p.Reason == "" {
						return false
					}
					count.wide++
				} else {
					if p.Reason != "" || i == 0 {
						return false
					}
					count.budget++
				}
				continue
			}
			x, ok := g.inspect(p, &count)
			if !ok || i == 0 && !naturalAgreement(*base, p, t.SkippedWide > 0) {
				return false
			}
			r.record(p.Root, "stress_"+t.Multiplier.String(), x)
		}
		if count != (gateCounts{t.Open, t.Closed, t.Unresolved, t.Due, t.Flattened, t.SkippedWide, t.SkippedBudget}) {
			return false
		}
		r.Stress = append(r.Stress, crossing(t.Due, t.Closed))
	}
	for i, cell := range c.Grid {
		if !r.cell(g, i, cell) {
			return false
		}
	}
	if r.Verdict == "DEMOTE" {
		r.Reasons = append(r.Reasons, "missed_forced_exit")
	}
	return true
}

func (r *ShadowGateReport) cell(g gateTape, i int, c LiquidityCell) bool {
	if c.Status != "NOT_QUALIFIED" || c.Cap != money.Int(int64(i/3+1)*5) ||
		c.MinDTE != [...]int{14, 22, 31}[i%3] || c.MaxDTE != [...]int{21, 30, 45}[i%3] ||
		c.Trades != len(c.Rolls) || c.Passed < c.Trades || c.Candidates < c.Passed || c.SkippedBudget < 0 ||
		c.SkippedBudget > c.Passed-c.Trades {
		return false
	}
	var counts gateCounts
	seen := map[string]bool{}
	expected := 0
	for _, p := range c.Rolls {
		x, ok := g.inspect(p, &counts)
		if !ok || seen[p.Root] {
			return false
		}
		seen[p.Root] = true
		expiry, _, _ := g.contract(p.Root, p.Long, p.Short)
		dte := gateDTE(expiry, g.ledger.Sessions[0].At)
		if dte < c.MinDTE || dte > c.MaxDTE {
			return false
		}
		for _, day := range g.ledger.Sessions {
			state := "OPEN"
			if p.ClosedAt != nil && day.At.Equal(*p.ClosedAt) || p.HeldAt != nil && day.At.Equal(*p.HeldAt) {
				state = p.State
			}
			expected++
			n := 0
			for _, o := range c.Observations {
				if o.Root == p.Root && o.At.Location() == time.UTC && o.At.Equal(day.At) && o.DTE == gateDTE(expiry, day.At) && o.State == state {
					n++
				}
			}
			if n != 1 {
				return false
			}
			if state != "OPEN" {
				break
			}
		}
		r.record(p.Root, fmt.Sprintf("calibration_%d", i), x)
	}
	if len(c.Observations) != expected || counts.open != c.Open || counts.closed != c.Closed || counts.held != c.Unresolved ||
		counts.due != c.Due {
		return false
	}
	ratio := func(a, b *money.Decimal) bool { return a == b || a != nil && b != nil && *a == *b }
	x := crossing(c.Due, c.Closed)
	filter := survivalRatio(c.Passed, c.Candidates)
	if !ratio(x.Survival, c.ExitSurvival) || !ratio(filter, c.FilterSurvival) {
		return false
	}
	r.Calibration = append(r.Calibration, GateCell{filter, x})
	return true
}

// A veto elsewhere can change free cash at the deadline, never the quotes
// for a retained pair. Compare every funded natural roll with its own ledger.
func naturalAgreement(a, b StressRoll, veto bool) bool {
	if *a.EntryAsk != *b.EntryAsk || *a.EntryBid != *b.EntryBid {
		return false
	}
	if a.State != b.State {
		if b.State == "CLOSED" {
			a, b = b, a
		}
		return veto && a.State == "CLOSED" && b.Reason == "insufficient_close_cash" &&
			b.HeldAt != nil && b.HeldAt.Equal(*a.ClosedAt)
	}
	if a.State == "CLOSED" {
		return *a.ExitBid == *b.ExitBid && *a.ExitAsk == *b.ExitAsk
	}
	return a.Reason == b.Reason && (a.HeldAt == nil || a.HeldAt.Equal(*b.HeldAt))
}
