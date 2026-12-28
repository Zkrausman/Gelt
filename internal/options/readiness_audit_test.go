package options

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"gelt/internal/money"
)

func readinessConfig() ViabilityConfig {
	return ViabilityConfig{CloseDTE: 7, FeePerContractUSD: money.MustParse("0.01")}
}

// All test captures are invented. One width per expiry group avoids
// accidental neighbors. The IBIT put exercises reversed near/wing order.
func readinessSeries(t *testing.T) (ContractTerms, []Snapshot) {
	t.Helper()
	var symbols []string
	var records []Snapshot
	for _, date := range []string{"2025-02-06", "2025-02-07", "2025-02-14"} {
		var quotes []chainQuote
		for _, root := range []string{"IBIT", "QQQ", "SPY"} {
			low, high := root+"250221C00100000", root+"250221C00105000"
			if root == "IBIT" {
				low, high = "IBIT250221P00050000", "IBIT250221P00052000"
			}
			if date == "2025-02-06" {
				symbols = append(symbols, low, high)
			}
			near, wing := chainQuote{Bid: "1.499", Ask: "1.5"}, chainQuote{Bid: "1", Ask: "1"}
			if date == "2025-02-07" {
				near.Bid = "1.497"
			}
			if date == "2025-02-14" {
				near.Bid, near.Ask = "1.599", "1.60"
			}
			switch root {
			case "IBIT":
				near, wing = wing, near
			case "QQQ":
				wing.Ask = "1.02"
			case "SPY":
				if date == "2025-02-14" {
					continue
				}
			}
			near.Symbol, wing.Symbol = low, high
			quotes = append(quotes, near, wing)
		}
		records = append(records, observed(t, date, 15, quotes...))
	}
	return creditTerms(t, symbols...), records
}

func TestReadinessCorpus(t *testing.T) {
	t.Parallel()
	terms, records := readinessSeries(t)
	for _, account := range []string{"2499.99", "2500", "2500.01"} {
		equity := money.MustParse(account)
		r, err := EvaluateReadiness(terms, records, readinessConfig(), equity)
		if err != nil || r.Schema != "gelt.options.readiness.v1" || !r.Tier3Locked || r.Route != "ROUTE_SHADOW_ONLY" ||
			r.Qualification != "NOT_QUALIFIED" || r.OptionsLiveUnlockUSD != "2500.00" || r.OptionsLiveLocked != (account == "2499.99") ||
			len(r.Roots) != 3 || len(r.Observations) != 3 || r.CollateralUSD != "75.00" || r.Terms != "VERIFIED_STANDARD_CONTRACTS" {
			t.Fatal(r, err)
		}
		again, err := EvaluateReadiness(terms, records, readinessConfig(), equity)
		if err != nil || !reflect.DeepEqual(r, again) {
			t.Fatal("unstable audit", err)
		}
		a, b, c := r.Roots["IBIT"], r.Roots["QQQ"], r.Roots["SPY"]
		if a.Valid != 2 || a.First != "2025-02-06" || a.Last != "2025-02-07" || a.Verdict != readinessPass ||
			a.MinEquity == nil || *a.MinEquity != "333.87" || len(a.Widths) != 4 {
			t.Fatal(a)
		}
		// $0.20 and $0.40 round trips on $50.00. Both sides of both
		// contracts contribute once. Stress adds four $0.02 fees.
		w := a.Widths[1]
		if w.Pairs != 2 || w.Width != "2.00" || !w.Clears || !w.Fits ||
			*w.MedianBPS != "60.000000000000000000" || *w.P90BPS != "80.000000000000000000" ||
			*w.MedianPct != "0.600000000000000000" || *w.P90Pct != "0.800000000000000000" ||
			*w.StressP90 != "96.000000000000000000" || w.PennyFloor != "204.000000000000000000" {
			t.Fatal(w)
		}
		if b.Valid != 2 || b.Verdict != readinessWide || b.MinEquity != nil || *b.Widths[3].P90BPS != "880.000000000000000000" ||
			c.Valid != 0 || c.Verdict != readinessThin || c.MinEquity != nil || c.First != "" || c.Last != "" || c.Widths[3].Missing != 2 ||
			c.Widths[3].MedianBPS != nil || c.Widths[3].P90Pct != nil {
			t.Fatal(b, c)
		}
	}
}

func TestReadinessFrontierBoundary(t *testing.T) {
	t.Parallel()
	for i, width := range []int{1, 2, 3, 5} {
		wing := fmt.Sprintf("SPY250221C%08d", (100+width)*1000)
		terms := creditTerms(t, callShort, wing)
		eval := func(bid, account string) ReadinessWidth {
			t.Helper()
			day := func(date, bid, ask string) Snapshot {
				return observed(t, date, 15, chainQuote{callShort, bid, ask, ""}, chainQuote{wing, "1", "1", ""})
			}
			tape := []Snapshot{day("2025-02-07", bid, "1.5"), day("2025-02-14", "1.6", "1.6")}
			r, err := EvaluateReadiness(terms, tape, readinessConfig(), money.MustParse(account))
			if err != nil || r.Roots["SPY"].Valid != 1 {
				t.Fatal(r, err)
			}
			return r.Roots["SPY"].Widths[i]
		}
		// ($0.67 + $0.08) / $50 = 150 bps inclusive. The 15% sleeve
		// needs $50.08. An extra 1e-16 per share must fail exactly.
		pass := eval("1.4933", "333.87")
		short := eval("1.4933", "333.86")
		fail := eval("1.4932999999999999", "2500")
		if !pass.Fits || !pass.Clears || *pass.MinEquity != "333.87" || *pass.StressP90 != "150.000000000000000000" ||
			short.Fits || *short.MinEquity != "333.87" || fail.MinEquity != nil {
			t.Fatal(pass, short, fail)
		}
	}
}

func TestReadinessEvidence(t *testing.T) {
	t.Parallel()
	terms, records := readinessSeries(t)
	cfg := readinessConfig()
	r, err := EvaluateReadiness(terms, records[:2], cfg, money.Int(500))
	if err != nil || r.Roots["IBIT"].Widths[1].Pending != 2 || r.Roots["IBIT"].Verdict != readinessThin {
		t.Fatal(r, err)
	}
	// A rejected center leg cannot be removed to manufacture a $1 vertical.
	center := "SPY250221C00100500"
	terms2 := creditTerms(t, callShort, center, callWing)
	entry := observed(t, "2025-02-07", 15, chainQuote{callShort, "1.5", "1.5", ""},
		chainQuote{center, "0", "1", ""}, chainQuote{callWing, "1", "1", ""})
	exit := observed(t, "2025-02-14", 15, chainQuote{callShort, "1.6", "1.6", ""}, chainQuote{callWing, "1", "1", ""})
	r, err = EvaluateReadiness(terms2, []Snapshot{entry, exit}, cfg, money.Int(500))
	if err != nil || r.Roots["SPY"].Valid != 0 || r.Roots["SPY"].Verdict != readinessThin {
		t.Fatal(r, err)
	}
	// Reject non-weekday observations even if the prices look usable.
	late := observed(t, "2025-02-08", 15, chainQuote{callShort, "1.5", "1.5", ""}, chainQuote{callWing, "1", "1", ""})
	if _, err := EvaluateReadiness(terms2, []Snapshot{late, exit}, cfg, money.Int(500)); err == nil {
		t.Fatal("weekend slot")
	}
	for _, mutate := range []func([]Snapshot){
		func(s []Snapshot) { s[0].At = time.Time{} },
		func(s []Snapshot) { s[0].At = s[0].At.Truncate(24 * time.Hour) },
		func(s []Snapshot) { s[1] = s[0] },
		func(s []Snapshot) { s[0].Name = s[1].Name },
		func(s []Snapshot) { s[0].Data = append([]byte(" "), s[0].Data...) },
		func(s []Snapshot) { s[0], s[1] = s[1], s[0] },
	} {
		s := append([]Snapshot(nil), records...)
		mutate(s)
		if _, err := EvaluateReadiness(terms, s, cfg, money.Int(500)); err == nil {
			t.Fatal("invalid evidence accepted")
		}
	}
	if _, err := EvaluateReadiness(ContractTerms{}, records, cfg, money.Int(500)); err == nil {
		t.Fatal("missing terms")
	}
}

func TestReadinessUniqueCaptures(t *testing.T) {
	t.Parallel()
	const far = "SPY250221C00103000"
	terms := creditTerms(t, callShort, callWing, far)
	day := func(d, near, middle string) Snapshot {
		return observed(t, d, 15, chainQuote{callShort, near, near, ""}, chainQuote{callWing, middle, middle, ""}, chainQuote{far, "1", "1", ""})
	}
	records := []Snapshot{day("2025-01-07", "2", "1.5"), day("2025-02-10", "2", "1.5"), day("2025-02-14", "2.2", "1.6")}
	r, err := EvaluateReadiness(terms, records, readinessConfig(), money.Int(500))
	if err != nil {
		t.Fatal(err)
	}
	// Two widths at 45 DTE, no new entry at 11 DTE.
	root := r.Roots["SPY"]
	if root.Valid != 1 || root.First != "2025-01-07" || root.Last != root.First ||
		root.Widths[0].Pairs != 1 || root.Widths[1].Pairs != 1 || root.Verdict != readinessPass {
		t.Fatal(root)
	}
}

func TestReadinessStrikeLadder(t *testing.T) {
	t.Parallel()
	for _, right := range []string{"C", "P"} {
		var symbols []string
		for i := 0; i < 6; i++ {
			symbols = append(symbols, fmt.Sprintf("SPY250221%s%08d", right, (100+i)*1000))
		}
		day := func(date string, step int) Snapshot {
			var rows []chainQuote
			for i, symbol := range symbols {
				level := 5 - i
				if right == "P" {
					level = i
				}
				price := fmt.Sprintf("1.%02d", step*level)
				rows = append(rows, chainQuote{symbol, price, price, ""})
			}
			return observed(t, date, 15, rows...)
		}
		records := []Snapshot{day("2025-02-07", 10), day("2025-02-14", 12)}
		r, err := EvaluateReadiness(creditTerms(t, symbols...), records, readinessConfig(), money.Int(500))
		if err != nil || r.Roots["SPY"].Valid != 1 {
			t.Fatal(right, err, r)
		}
		for i, want := range []int{5, 4, 3, 1} {
			w := r.Roots["SPY"].Widths[i]
			if w.Pairs != want || w.MedianBPS == nil || *w.MedianBPS != "0.000000000000000000" || w.MinEquity == nil {
				t.Fatal(right, w)
			}
		}
	}
}
