package barbell500

import (
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"gelt/internal/money"
)

func rotationFixture() panel {
	p := panel{rows: map[string][]bar{}}
	for _, s := range gicsSource.symbols {
		rows := make([]bar, 220)
		for j := range rows {
			rows[j] = bar{money.Int(100), money.Int(100)}
		}
		p.rows[s] = rows
	}
	return p
}

func TestGICS11SplitFloor(t *testing.T) {
	p := rotationFixture()
	r := rotationRules[2]
	for _, stress := range []int64{1, 2, 3} {
		for _, gross := range []string{"199.999999999999999999", "200", "220"} {
			g := money.MustParse(gross)
			b := newRotationBasket(p, stress)
			factor := one.Add(b[0].buy)
			b[0].cash = g.Mul(factor)
			c := rotationChoice{{symbol: "XLU", variance: one}, {symbol: "XLC", variance: one}}
			if gross == "220" {
				c[1].variance = money.MustParse("1.44")
			}
			got, err := b.rotate(0, c, r)
			if err != nil {
				t.Fatal(err)
			}
			want := money.Int(100)
			if g.Cmp(money.Int(200)) < 0 {
				want = money.Decimal{}
			}
			if got[0].held != "XLU" || (got[1].held == "XLC") != (!want.IsZero()) ||
				got[1].units.Mul(money.Int(100)) != want || got[0].units.Mul(money.Int(100)) != g.Sub(want) ||
				got.fees() != g.Mul(b[0].buy) || got.equity(0).Add(got.fees()) != b.equity(0) {
				t.Fatal(stress, gross, got[0].held, got[1].held, got[0].units, got[1].units)
			}
		}
	}
	// At equal $225 before fees the intended split is $100/$125.
	// Funding the fee first leaves the smaller leg short.
	c := rotationChoice{{symbol: "XLC", variance: money.Int(25)}, {symbol: "XLU", variance: money.Int(16)}}
	if c.split(capUSD, 2) != [2]money.Decimal{money.Int(100), money.Int(125)} {
		t.Fatal("boundary refused")
	}
	b, err := newRotationBasket(p, 1).rotate(0, c, r)
	if err != nil || b[0].held != "XLC" || b[1].held != "" || b[1].sides != 0 {
		t.Fatal("sub-floor second side", err)
	}
}

func TestGICS11RankAndVeto(t *testing.T) {
	p := rotationFixture()
	for _, s := range []string{"SPY", "XLY", "XLK", "BIL"} {
		p.rows[s][199].close = money.Int(102)
	}
	c := rotationRank(p, 200)
	if c[0].symbol != "XLK" || c[1].symbol != "XLY" || c[0].score != money.MustParse("0.02").Quo(annualVariance(p.rows["XLK"], 200)) {
		t.Fatal("wrong rank, tie, or gain exponent", c)
	}
	p.rows["XLK"][200].close = money.Int(20)
	if rotationRank(p, 200) != c {
		t.Fatal("used current close")
	}
	r := rotationRules[3]
	b, err := newRotationBasket(p, 1).rotate(200, c, r)
	if err != nil {
		t.Fatal(err)
	}
	challenge := rotationChoice{{symbol: "IEF", variance: one}, {symbol: "XLB", variance: one}}
	for _, n := range []int{1, 9, 10} {
		next, err := b.rotate(200+n, challenge, r)
		if err != nil || (next[0].held == "IEF") != (n == 10) {
			t.Fatal("hold", n, err, next[0].held)
		}
	}
	// The latest completed SPY close equals its 200-session mean.
	p.rows["SPY"][200].close = money.Int(98)
	p.rows["SPY"][201].close = money.Int(100)
	veto := rotationRank(p, 202)
	next, err := b.rotate(202, veto, r)
	if err != nil || veto[0].symbol != "BIL" || next[0].held != "BIL" || next[1].held != "" || next[0].sides+next[1].sides != 5 {
		t.Fatal("SPY equality must override hold", err, veto)
	}
}

func TestGICS11BreakerTiming(t *testing.T) {
	p := rotationFixture()
	for j, v := range []int64{100, 60, 80, 100} {
		p.rows["GLD"][j].open = money.Int(v)
	}
	for _, rule := range rotationRules {
		a := rotationAccount{basket: newRotationBasket(p, 1), audit: audit{high: money.Int(500)}, counts: map[string]int{}}
		for i := range 4 {
			if err := a.advance(bearStart+int64(i)*day, i, rotationChoice{{symbol: "GLD"}}, rule, false); err != nil {
				t.Fatal(err)
			}
			if i == 1 && (!a.audit.Halted || (a.basket[0].held != "") != (rule == rotationRules[0])) {
				t.Fatal(rule.id, "gap timing")
			}
		}
		exit := money.Int(60)
		if rule == rotationRules[0] {
			exit = money.Int(80)
		}
		fee := money.MustParse("0.0005")
		want := money.Int(275).Add(capUSD.Quo(one.Add(fee)).Quo(money.Int(100)).Mul(exit).Mul(one.Sub(fee)))
		if a.audit.Final != want || a.basket[0].sides != 2 || !a.audit.Halted {
			t.Fatal(rule.id, a.audit.Final, want)
		}
	}
	// A proposed fee alone breaches 85% of peak. The proposal is discarded.
	a := rotationAccount{basket: newRotationBasket(p, 1), audit: audit{high: money.Int(588).Add(money.MustParse("0.2"))}, counts: map[string]int{}}
	if err := a.advance(bearStart, 0, rotationChoice{{symbol: "GLD"}}, rotationRules[1], false); err != nil || !a.audit.Halted || a.basket[0].sides != 0 || a.audit.Final != money.Int(500) {
		t.Fatal("projected fee breach", err)
	}
}

func TestGICS11ClosedDaysAndTerminal(t *testing.T) {
	p := rotationFixture()
	sessions := []int64{end - 4*day, end - day}
	plan := []rotationChoice{{{symbol: "XLE"}}, {{symbol: "XLE"}}}
	row, err := rotationReplay(p, sessions, plan, rotationRules[3], 1, false)
	if err != nil {
		t.Fatal(err)
	}
	fee := capUSD.Quo(money.MustParse("1.0005")).Mul(money.MustParse("0.0005"))
	idle := money.Int(917*500 + 3*275 + 500).Sub(fee.Mul(money.Int(2)))
	equity := money.Int(921 * 500).Sub(fee.Mul(money.Int(5)))
	if row.Sides != 2 || row.Observations != 921 || row.Sessions != 2 || row.Idle != idle.Mul(money.Int(100)).Quo(equity).Fixed(18) ||
		row.Fees != fee.Mul(money.Int(2)).Fixed(18) || !slices.Equal(row.Top, []string{"XLE"}) {
		t.Fatal(row)
	}
}

// Synthetic header fixtures share the Batch 51 exchange closures. No
// history or private data is needed to exercise either canonical encoding.
func rotationSessions() []int64 {
	const closed = `
2020-09-07 2020-11-26 2020-12-25
2021-01-01 2021-01-18 2021-02-15 2021-04-02 2021-05-31 2021-07-05 2021-09-06 2021-11-25 2021-12-24
2022-01-17 2022-02-21 2022-04-15 2022-05-30 2022-06-20 2022-07-04 2022-09-05 2022-11-24 2022-12-26
2023-01-02 2023-01-16 2023-02-20 2023-04-07 2023-05-29 2023-06-19 2023-07-04 2023-09-04 2023-11-23 2023-12-25
2024-01-01 2024-01-15 2024-02-19 2024-03-29 2024-05-27 2024-06-19 2024-07-04 2024-09-02 2024-11-28 2024-12-25
2025-01-01 2025-01-09 2025-01-20 2025-02-17 2025-04-18 2025-05-26 2025-06-19 2025-07-04 2025-09-01`
	var sessions []int64
	for ts := int64(1595808000); ts < end; ts += day {
		d := time.Unix(ts, 0).UTC()
		if d.Weekday() != time.Saturday && d.Weekday() != time.Sunday && !strings.Contains(closed, d.Format(time.DateOnly)) {
			sessions = append(sessions, ts)
		}
	}
	return sessions
}

func TestGICS11UniverseAndCutoff(t *testing.T) {
	marshal := func(v any) []byte {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	for _, source := range []rotationSource{gicsSource, macroSource} {
		encode := func(obj any) []byte {
			raw := marshal(obj)
			if source.lf {
				raw = append(raw, '\n')
			}
			return raw
		}
		for _, mode := range []string{"ok", "stock", "missing", "holdout", "cutoff", "checksum", "calendar", "feed"} {
			symbols := slices.Clone(source.symbols)
			if mode == "stock" {
				symbols[1] = "AAPL"
			}
			if mode == "missing" {
				symbols = symbols[1:]
			}
			pins := map[string]string{}
			for _, s := range symbols {
				pins[s] = digest([]byte(s))
			}
			sessions := rotationSessions()
			if mode == "cutoff" {
				sessions[len(sessions)-1] = end
			}
			if mode == "calendar" {
				sessions[1] = sessions[0]
			}
			feed := source.feed
			if mode == "feed" {
				feed = "unknown"
			}
			m := map[string]any{
				"symbols": symbols, "trainval": pins, "schema": source.schema, "holdout_materialized": mode == "holdout",
				"start": sessions[0], "end": end, "end_exclusive_utc": "2025-09-11T00:00:00Z", "sessions": sessions,
				"total_common_sessions": 1288, "trainval_sessions": 1288, "venue": "alpaca-etf", "timeframe": "1d",
				"provenance": billOrigin{Adjustment: "all", Dividends: true, Feed: feed, Source: "alpaca:stocks", Splits: true, Timeframe: "1d", TotalReturn: true},
			}
			src := source
			src.manifest = digest(encode(m))
			raw := encode(map[string]any{"manifest": m, "sha256": src.manifest})
			src.envelope = digest(raw)
			if mode == "checksum" {
				raw = append(raw, ' ')
			}
			_, err := src.header(raw)
			if (err == nil) != (mode == "ok") || (mode == "stock" || mode == "missing") && !errors.Is(err, ErrGICSUniverse) {
				t.Fatal(src.schema, mode, err)
			}
		}
	}
	source := gicsSource
	// Rehash the malformed payloads so checksum rejection cannot mask
	// failure to check OHLC or the exclusive endpoint.
	dir, err := os.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = dir.Close() }()
	for _, mode := range []string{"ok", "cutoff", "ohlc", "digest"} {
		ts := int64(end - day)
		if mode == "cutoff" {
			ts = end
		}
		bar := map[string]any{"ts": ts, "o": "1", "c": "2", "l": "1", "h": "2"}
		if mode == "ohlc" {
			bar["o"] = "3"
		}
		raw := marshal(map[string]any{"symbol": "XLE", "bars": []any{bar}})
		pin := digest(raw)
		if mode == "digest" {
			pin = digest([]byte("other"))
		}
		if err := os.WriteFile(dir.Name()+"/"+pin+".json", raw, 0600); err != nil {
			t.Fatal(err)
		}
		source.symbols = []string{"XLE"}
		h := billHeader{crisisHeader: crisisHeader{Sessions: []int64{ts}, Pins: map[string]string{"XLE": pin}}}
		_, err := source.load(dir, h)
		if (err == nil) != (mode == "ok") {
			t.Fatal(mode, err)
		}
	}
}

func TestGICS11UnsaleableLotWithoutRotation(t *testing.T) {
	p := rotationFixture()
	r := rotationRules[2]
	c := rotationChoice{{symbol: "XLC", variance: one}, {symbol: "XLU", variance: one}}
	b, err := newRotationBasket(p, 1).rotate(0, c, r)
	if err != nil {
		t.Fatal(err)
	}
	p.rows["XLC"][1].open = money.Int(5)
	p.rows["XLU"][1].open = money.Int(200)
	if b.equity(1).Cmp(money.Int(500)) <= 0 || b[0].value(1).Cmp(money.Int(10)) >= 0 {
		t.Fatal("fixture must stay funded with a sub-minimum lot")
	}
	for _, picks := range []rotationChoice{c, {c[1], c[0]}} {
		next, err := b.rotate(1, picks, r)
		if err != nil {
			t.Fatal("unchanged membership triggered a sale", err)
		}
		for j, leg := range next {
			if leg.held != b[j].held || leg.units != b[j].units || leg.entered != 0 || leg.sides != 1 || leg.fees != b[j].fees || leg.cash != b[j].cash {
				t.Fatal("lot changed on drift or rank swap", j)
			}
		}
	}
	if _, err := b.rotate(1, rotationChoice{{symbol: "BIL"}}, r); !errors.Is(err, errInvalid) {
		t.Fatal("real sale must enforce the $10 minimum", err)
	}
}

func TestGICS11VarianceDriftPreservesSelectedLots(t *testing.T) {
	p := rotationFixture()
	entry := rotationChoice{{symbol: "XLC", variance: one}, {symbol: "XLU", variance: one}}
	drift := entry
	drift[1].variance = money.Int(4)
	for _, rule := range rotationRules[2:] {
		initial := newRotationBasket(p, 1)
		b, err := initial.rotate(0, entry, rule)
		if err != nil || b[0].held != "XLC" || b[1].held != "XLU" {
			t.Fatal(rule.id, "expected two entries", err)
		}
		// Same $100 opens. Test after any minimum hold has expired.
		i := max(1, rule.hold)
		for _, picks := range []rotationChoice{drift, {drift[1], drift[0]}} {
			next, err := b.rotate(i, picks, rule)
			if err != nil {
				t.Fatal(err)
			}
			for j, leg := range next {
				old := b[j]
				if leg.held != old.held || leg.units != old.units || leg.entered != 0 || leg.sides != 1 || leg.cash != old.cash || leg.fees != old.fees {
					t.Fatalf("%s variance drift changed lot %d, sides %d/%d", rule.id, j, next[0].sides, next[1].sides)
				}
			}
		}
		// A new account must still apply the floor and buy only XLC.
		fresh, err := initial.rotate(i, drift, rule)
		if err != nil || fresh[0].held != "XLC" || fresh[1].held != "" || fresh[1].sides != 0 {
			t.Fatal(rule.id, "fresh allocation ignored entry floor", err)
		}
		// A change of membership still sells both lots and sizes anew.
		changed := drift
		changed[1].symbol = "XLP"
		next, err := b.rotate(i, changed, rule)
		if err != nil || next[0].held != "XLC" || next[1].held != "" || next[0].sides != 3 || next[1].sides != 2 {
			t.Fatal(rule.id, "actual change did not apply the floor", err)
		}
	}
}
