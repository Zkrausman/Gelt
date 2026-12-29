package options

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"gelt/internal/money"
)

func guardTape(t *testing.T, roots ...string) guardFixture {
	t.Helper()
	f := benchFixture(t, roots...)
	for _, root := range roots {
		f.Spots[root] = "100"
	}
	for _, o := range f.Observations {
		for i := 0; i < len(o.Quotes); i += 2 {
			q := o.Quotes[i:]
			q[0].Bid, q[0].Ask = "1.21", "1.25"
			q[1].Symbol = strings.Replace(q[1].Symbol, "105000", "100500", 1)
		}
	}
	benchTerms(t, &f)
	return guardFixture{rollFixture: f}
}

func guardReport(t *testing.T, f guardFixture, dte int) PortfolioGuardReport {
	t.Helper()
	r, err := ReplayPortfolioGuard(benchJSON(t, f), dte)
	if err != nil {
		t.Fatal(err)
	}
	if r.StressLocks != f.StressLocks || !r.Synthetic || len(r.Snapshots) != len(f.Observations) {
		t.Fatal("incomplete or unlocked report", r)
	}
	for _, s := range r.Snapshots {
		if s.Free.Sign() < 0 || s.Cap != r.InitialCash.Add(s.ClosedPnL).Mul(money.MustParse("0.15")) ||
			s.Collateral.Cmp(s.Cap) > 0 || s.MaxLoss.Cmp(s.Collateral) > 0 ||
			s.Free.Add(s.Collateral) != r.InitialCash.Add(s.ClosedPnL) || len(s.Candidates) != len(f.Spots) {
			t.Fatal("unreconciled snapshot", s)
		}
	}
	return r
}

func TestPortfolioGuardGrossBeforePremium(t *testing.T) {
	t.Parallel()
	d := money.MustParse
	f := guardTape(t, "QQQ", "SPY")
	r := guardReport(t, f, 2)
	s := r.Snapshots[0]
	first, second := s.Candidates[0], s.Candidates[1]
	if !bytes.Equal(benchJSON(t, r), benchJSON(t, guardReport(t, f, 2))) ||
		r.InitialCash != d("500") || r.Snapshots[0].Cap != d("75") || r.Fee != d("0.655") ||
		s.Verdict != "REJECT" || s.Open != 1 || s.Free != d("447.38") ||
		s.Collateral != d("52.62") || s.MaxLoss != d("36.62") || first.Root != "QQQ" ||
		first.Verdict != "PASS" || first.Reason != "admitted" || second.Root != "SPY" ||
		second.Verdict != "REJECT" || second.Reason != "collateral_cap" {
		t.Fatal(r.Snapshots[0].Cap, s)
	}
	for _, row := range s.Candidates {
		if row.Side != "credit" || row.Width != d("50") || row.EntryCost != d("-16") ||
			row.Collateral != d("52.62") || row.MaxLoss != d("36.62") || row.Deadline != "2025-02-19" {
			t.Fatal(row)
		}
	}
	if first.MaxLoss.Add(second.MaxLoss) != d("73.24") || first.Collateral.Add(second.Collateral) != d("105.24") {
		t.Fatal(s)
	}
	// The exact boundary admits both. The preceding representable input
	// misses it even though cent rounding would show the same cash.
	f.Cash = "701.60"
	r = guardReport(t, f, 2)
	if r.Snapshots[0].Cap != d("105.24") || r.Snapshots[0].Open != 2 || r.Snapshots[0].Verdict != "PASS" {
		t.Fatal(r.Snapshots[0])
	}
	f.Cash = "701.5999999999999999"
	r = guardReport(t, f, 2)
	if r.Snapshots[0].Cap != d("105.239999999999999985") || r.Snapshots[0].Open != 1 {
		t.Fatal(r.Snapshots[0].Cap, r.Snapshots[0])
	}
	f.Cash = "52.6199999999999999"
	s = guardReport(t, f, 2).Snapshots[0]
	if s.Open != 0 || s.Free != d(f.Cash) || s.Candidates[0].Reason != "insufficient_cash" {
		t.Fatal(s)
	}
}

func TestPortfolioGuardMixedAccountAndCloses(t *testing.T) {
	t.Parallel()
	f := guardFixture{rollFixture: matchedFixture(t, "IBIT", "QQQ", "SPY"),
		Sides: map[string]string{"IBIT": "debit", "QQQ": "credit", "SPY": "debit"}}
	f.Cash = "2100"
	d := money.MustParse
	r := guardReport(t, f, 2)
	s := r.Snapshots[0]
	// The shared 15% cap admits more than the old benchmark's $250.
	if r.Snapshots[0].Cap != d("315") || s.Verdict != "PASS" || s.Open != 3 || s.Free != d("1792.14") ||
		s.Collateral != d("307.86") || s.MaxLoss != d("272.86") ||
		s.Candidates[0].Collateral != d("52.62") || s.Candidates[1].Collateral != d("202.62") ||
		s.Candidates[2].EntryCost != d("50") {
		t.Fatal(s)
	}
	for _, held := range r.Snapshots[1:7] {
		if held.Verdict != "HOLD" || held.Open != 3 || held.Free != s.Free || held.Collateral != s.Collateral {
			t.Fatal(held)
		}
		for i, row := range held.Candidates {
			if row.Verdict != "HOLD" || row.Reason != "root_occupied" || row.Long != s.Candidates[i].Long ||
				row.Short != s.Candidates[i].Short || row.Net != nil {
				t.Fatal(row)
			}
		}
	}
	exit := r.Snapshots[7]
	if exit.Open != 0 || exit.Verdict != "PASS" || !exit.Collateral.IsZero() || !exit.MaxLoss.IsZero() ||
		exit.ClosedPnL != d("-22.86") || exit.Free != d("2077.14") || r.Snapshots[8].Free != exit.Free {
		t.Fatal(exit)
	}
	for i, row := range exit.Candidates {
		if row.Reason != "forced_close" || row.CloseDTE == nil || *row.CloseDTE != 2 ||
			row.Net == nil || *row.Net != d([]string{"22.38", "-67.62", "22.38"}[i]) {
			t.Fatal(row)
		}
	}
	// Sunday deadline rolls back to Friday, before Presidents Day.
	row := guardReport(t, f, 5).Snapshots[5].Candidates[1]
	if row.Reason != "forced_close" || row.Deadline != "2025-02-14" || *row.CloseDTE != 7 {
		t.Fatal(row)
	}
}

func TestPortfolioGuardOccupiedThenReallocate(t *testing.T) {
	t.Parallel()
	f := guardTape(t, "IBIT", "SPY")
	for i := range f.Observations {
		o := &f.Observations[i]
		o.Quotes = o.Quotes[2:] // Only SPY at entry.
		if i > 0 {
			// Eligible replacement on the same root cannot displace a hold.
			o.Quotes = append(o.Quotes, chainQuote{"SPY250307P00099500", "1", "1.05", o.At},
				chainQuote{"SPY250307P00100000", "1.21", "1.25", o.At})
		}
		if i == 7 {
			// IBIT sorts before the root releasing the required capital.
			o.Quotes = slices.Insert(o.Quotes, 0, chainQuote{"IBIT250307P00099500", "1", "1.05", o.At},
				chainQuote{"IBIT250307P00100000", "1.21", "1.25", o.At})
		}
	}
	f.Observations = f.Observations[:8]
	benchTerms(t, &f.rollFixture)
	r := guardReport(t, f, 2)
	for _, s := range r.Snapshots[1:7] {
		if s.Open != 1 || s.Candidates[1].Reason != "root_occupied" || s.Candidates[1].Short != "SPY250221C00100000" {
			t.Fatal(s)
		}
	}
	s := r.Snapshots[7]
	if s.Verdict != "PASS" || s.Open != 1 || s.Candidates[0].Short != "IBIT250307P00100000" ||
		s.Candidates[0].Reason != "admitted" || s.Candidates[1].Reason != "forced_close" ||
		s.ClosedPnL != money.MustParse("-11.62") || s.Free != money.MustParse("435.76") {
		t.Fatal(s)
	}
	// At the exact initial limit, the SPY loss blocks IBIT in the same session.
	f.Cash = "350.80"
	s = guardReport(t, f, 2).Snapshots[7]
	if s.Cap != money.MustParse("50.877") || s.Free != money.MustParse("339.18") ||
		s.Open != 0 || s.Candidates[0].Reason != "collateral_cap" || s.Candidates[1].Reason != "forced_close" {
		t.Fatal(s)
	}
}

func TestPortfolioGuardRefusals(t *testing.T) {
	t.Parallel()
	reject := func(t *testing.T, raw []byte, dte int) {
		t.Helper()
		if r, err := ReplayPortfolioGuard(raw, dte); err == nil || r.Schema != "" || r.Snapshots != nil {
			t.Fatal("accepted or returned partial evidence")
		}
	}
	for name, mutate := range map[string]func(*guardFixture){
		"synthetic":   func(f *guardFixture) { f.Synthetic = false },
		"status":      func(f *guardFixture) { f.Status = "QUALIFIED" },
		"route":       func(f *guardFixture) { f.Route = "other" },
		"tier":        func(f *guardFixture) { f.Tier3Locked = false },
		"allocation":  func(f *guardFixture) { f.LiveAllocated = "0" },
		"unlock":      func(f *guardFixture) { f.OptionsLiveUnlockUSD = "2500" },
		"cash":        func(f *guardFixture) { f.Cash = "0" },
		"terms":       func(f *guardFixture) { f.Terms = json.RawMessage("{}") },
		"root":        func(f *guardFixture) { f.Spots = map[string]string{"XYZ": "100"} },
		"unrequested": func(f *guardFixture) { f.Spots = map[string]string{"QQQ": "100"} },
		"side":        func(f *guardFixture) { f.Sides = map[string]string{"SPY": "other"} },
		"gap":         func(f *guardFixture) { f.Observations = slices.Delete(f.Observations, 5, 6) },
		"nonUTC":      func(f *guardFixture) { f.Observations[0].At = "2025-02-07T10:30:00-05:00" },
		"offHours":    func(f *guardFixture) { f.Observations[0].At = "2025-02-07T21:00:01Z" },
		"future":      func(f *guardFixture) { f.Observations[8].Quotes[0].Timestamp = "2025-02-20T15:30:00.1Z" },
		"stale":       func(f *guardFixture) { f.Observations[7].Quotes[0].Timestamp = "2025-02-19T15:14:59Z" },
		"lateTerm":    func(f *guardFixture) { f.Observations[8].Quotes[1].Symbol = "SPY250221C00101000" },
		"substitute": func(f *guardFixture) {
			f.Observations[7].Quotes[1].Symbol = "SPY250221C00101000"
			benchTerms(t, &f.rollFixture)
		},
		"unfunded": func(f *guardFixture) { f.Observations[7].Quotes[0].Ask = "1.5000000000000001" },
		"impossible": func(f *guardFixture) {
			f.Observations[7].Quotes[1].Bid = "1.3"
			f.Observations[7].Quotes[1].Ask = "1.31"
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := guardTape(t, "SPY")
			mutate(&f)
			reject(t, benchJSON(t, f), 2)
		})
	}
	raw := benchJSON(t, guardTape(t, "SPY"))
	reject(t, raw, 1)
	reject(t, raw, 45)
	reject(t, bytes.Replace(raw, []byte("{"), []byte(`{"route":"ROUTE_SHADOW_ONLY",`), 1), 2)
	reject(t, bytes.Replace(raw, []byte(`"adjusted":false`), []byte(`"adjusted":true`), 1), 2)
	reject(t, bytes.Replace(raw, []byte(`"tier3_locked":true,`), nil, 1), 2)
}

func TestPortfolioGuardNoEligibleAndWorstClose(t *testing.T) {
	t.Parallel()
	f := guardTape(t, "SPY")
	f.Observations[0].Quotes[1].Bid = "0"
	s := guardReport(t, f, 2).Snapshots[0]
	if s.Verdict != "HOLD" || s.Open != 0 || s.Candidates[0].Reason != "no_eligible_pair" || s.Free != money.Int(500) {
		t.Fatal(s)
	}
	f = guardTape(t, "SPY")
	f.Observations[7].Quotes[0].Ask = "1.50"
	r := guardReport(t, f, 2)
	if r.Snapshots[7].Free != money.MustParse("463.38") || r.Snapshots[7].ClosedPnL != money.MustParse("-36.62") {
		t.Fatal(r.Snapshots[7])
	}
}

func TestPortfolioGuardReentryAfterLoss(t *testing.T) {
	t.Parallel()
	f := guardTape(t, "QQQ", "SPY")
	f.Cash = "701.60"
	for i := 0; i < 4; i += 2 {
		f.Observations[7].Quotes[i].Ask = "1.50" // close at full width
	}
	for i := range f.Observations[8].Quotes {
		q := &f.Observations[8].Quotes[i]
		q.Symbol = strings.Replace(q.Symbol, "250221", "250307", 1)
	}
	benchTerms(t, &f.rollFixture)
	r := guardReport(t, f, 2)
	start, exit, next := r.Snapshots[0], r.Snapshots[7], r.Snapshots[8]
	if start.Open != 2 || exit.Open != 0 || exit.Free != money.MustParse("628.36") ||
		exit.ClosedPnL != money.MustParse("-73.24") {
		t.Fatal(start, exit)
	}
	limit := exit.Free.Mul(money.MustParse("0.15"))
	if exit.Cap != limit || next.Cap != limit || next.Open != 1 || next.Collateral.Cmp(limit) > 0 || next.Free != money.MustParse("575.74") ||
		next.Candidates[1].Reason != "collateral_cap" {
		t.Fatalf("after losses limit=%s open=%d gross=%s free=%s", limit, next.Open, next.Collateral, next.Free)
	}
}
