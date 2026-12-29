package options

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"gelt/internal/money"
)

func ledgerFixture(t *testing.T, day int, roots ...string) Snapshot {
	t.Helper()
	at := time.Date(2025, 2, day, 15, 30, 0, 0, time.UTC)
	r := chainRecord{Date: at.Format(time.DateOnly), Feed: "indicative"}
	stamp := at.Add(-15 * time.Minute).Format(time.RFC3339Nano)
	for _, root := range roots {
		long := chainQuote{root + "250221C00100000", "1.40", "1.50", stamp}
		if day >= 19 {
			long.Bid, long.Ask = "1.80", "2.00"
		}
		r.Quotes = append(r.Quotes, long, chainQuote{root + "250221C00105000", "1.00", "1.05", stamp})
	}
	return ledgerSnapshot(t, r, at)
}

func ledgerSnapshot(t *testing.T, r chainRecord, at time.Time) Snapshot {
	t.Helper()
	data, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	return Snapshot{Name: fmt.Sprintf("%x.json", sha256.Sum256(data)), Data: data, At: at}
}

func changeLedgerDay(t *testing.T, s Snapshot, change func(*chainRecord)) Snapshot {
	t.Helper()
	var r chainRecord
	if err := json.Unmarshal(s.Data, &r); err != nil {
		t.Fatal(err)
	}
	change(&r)
	return ledgerSnapshot(t, r, s.At)
}

func ledgerSeries(t *testing.T, roots ...string) ([]Snapshot, map[string]money.Decimal) {
	t.Helper()
	spots := map[string]money.Decimal{}
	for _, root := range roots {
		spots[root] = money.Int(101)
	}
	var series []Snapshot
	for _, day := range []int{7, 10, 11, 12, 13, 14, 18, 19, 20} {
		series = append(series, ledgerFixture(t, day, roots...))
	}
	return series, spots
}

func TestForwardLedgerNaturalPrices(t *testing.T) {
	series, spots := ledgerSeries(t, "IBIT", "QQQ", "SPY")
	fee := money.MustParse("0.655")
	r, err := ReplayForwardLedger(series, spots, money.Int(500), fee, 2)
	if err != nil || r.Status != "NOT_QUALIFIED" || !r.Tier3Locked || r.Route != "ROUTE_SHADOW_ONLY" ||
		r.OptionsLiveUnlockUSD != "2500.00" || r.LiveAllocated != "0.00" || r.Feed != "indicative" ||
		r.Open != 0 || r.Closed != 3 || r.FlattenedAtDTE2 != 3 || r.Unresolved != 0 || r.Reconciliation != "RECONCILED" {
		t.Fatal(err, r)
	}
	if r.EntryDebit != money.Int(150) || r.Fees != money.MustParse("7.86") || r.Realized != money.MustParse("67.14") ||
		r.Unrealized == nil || !r.Unrealized.IsZero() || r.Equity == nil || *r.Equity != money.MustParse("567.14") ||
		r.Cash != *r.Equity || !r.OpenRisk.IsZero() || !r.ExitReserve.IsZero() ||
		r.Drag != money.Int(60) || r.DragBPS != money.Int(4000) {
		t.Fatal(r)
	}
	h := sha256.New()
	for i, s := range series {
		if _, err := fmt.Fprintf(h, "%s=%s\n", s.Name, s.At.Format(time.RFC3339Nano)); err != nil {
			t.Fatal(err)
		}
		if r.Sessions[i].SHA256 != fmt.Sprintf("%x", sha256.Sum256(s.Data)) || r.Sessions[i].At != s.At {
			t.Fatal(r.Sessions[i])
		}
	}
	if r.InputSHA256 != fmt.Sprintf("%x", h.Sum(nil)) || len(r.Sessions[8].Events) != 0 {
		t.Fatal(r)
	}
	for i, root := range []string{"IBIT", "QQQ", "SPY"} {
		open, mark, closeEvent := r.Sessions[0].Events[i], r.Sessions[1].Events[i], r.Sessions[7].Events[i]
		if open.Root != root || open.Action != "OPEN" || open.DTE != 14 || *open.LongPrice != money.MustParse("1.5") ||
			*open.ShortPrice != money.Int(1) || *open.Unrealized != money.Int(-15) || open.Drag != money.MustParse("7.5") ||
			mark.Action != "MARK" || *mark.LongPrice != money.MustParse("1.4") || *mark.ShortPrice != money.MustParse("1.05") ||
			!mark.Drag.IsZero() || closeEvent.Action != "CLOSE" || closeEvent.DTE != 2 || closeEvent.Long != open.Long ||
			closeEvent.Short != open.Short || *closeEvent.LongPrice != money.MustParse("1.8") ||
			*closeEvent.ShortPrice != money.MustParse("1.05") || closeEvent.Drag != money.MustParse("12.5") {
			t.Fatal(open, mark, closeEvent)
		}
	}
}

func TestForwardLedgerOpenAndEarlyClose(t *testing.T) {
	series, spots := ledgerSeries(t, "SPY")
	for _, cash := range []money.Decimal{money.MustParse("2499.99"), money.Int(2500), money.Int(3000)} {
		r, err := ReplayForwardLedger(series[:2], spots, cash, money.MustParse("0.65"), 2)
		if err != nil || r.LiveAllocated != "0.00" || r.OptionsLiveUnlockUSD != "2500.00" || r.Closed != 0 || r.Open != 1 ||
			r.Realized != money.MustParse("-1.3") || *r.Unrealized != money.Int(-15) || r.Cash != cash.Sub(money.MustParse("51.3")) ||
			*r.Equity != cash.Sub(money.MustParse("16.3")) || r.ExitReserve != money.MustParse("1.3") ||
			r.OpenRisk != money.MustParse("52.6") || r.DragBPS != money.Int(1500) {
			t.Fatal(err, r)
		}
	}
	// Monday Feb 17 is a holiday. Friday Feb 14 is the final safe close.
	r, err := ReplayForwardLedger(series[:6], spots, money.Int(100), money.Int(0), 4)
	if err != nil || r.Closed != 1 || r.FlattenedAtDTE2 != 0 || r.Sessions[5].Events[0].DTE != 7 || r.Realized != money.Int(-15) {
		t.Fatal(err, r)
	}
}

func TestForwardLedgerUnresolved(t *testing.T) {
	for name, change := range map[string]func(*chainRecord){
		"short_missing":       func(r *chainRecord) { r.Quotes = r.Quotes[:1] },
		"long_missing":        func(r *chainRecord) { r.Quotes = []chainQuote{} },
		"short_stale":         func(r *chainRecord) { r.Quotes[1].Timestamp = r.Date + "T15:14:59.999999999Z" },
		"long_invalid_quote":  func(r *chainRecord) { r.Quotes[0].Bid = "3" },
		"short_invalid_quote": func(r *chainRecord) { r.Quotes[1].Ask = "0" },
		"invalid_vertical":    func(r *chainRecord) { r.Quotes[0].Bid, r.Quotes[0].Ask = "7", "7.5" },
	} {
		t.Run(name, func(t *testing.T) {
			for _, index := range []int{1, 7} {
				series, spots := ledgerSeries(t, "SPY")
				series[index] = changeLedgerDay(t, series[index], change)
				r, err := ReplayForwardLedger(series, spots, money.Int(500), money.MustParse("0.65"), 2)
				if err != nil || r.Unresolved != 1 || r.Reconciliation != "UNRESOLVED_HOLD" || r.Open != 1 ||
					r.Closed != 0 || r.FlattenedAtDTE2 != 0 || r.Equity != nil || r.Unrealized != nil ||
					r.Cash != money.MustParse("448.7") || r.OpenRisk != money.MustParse("52.6") ||
					r.ExitReserve != money.MustParse("1.3") || r.Realized != money.MustParse("-1.3") || r.Drag != money.MustParse("7.5") {
					t.Fatal(err, r)
				}
				e := r.Sessions[index].Events[0]
				if e.Action != "UNRESOLVED_HOLD" || e.Reason != name || e.LongPrice != nil || e.ShortPrice != nil ||
					e.Unrealized != nil || len(r.Sessions[index+1].Events) != 0 {
					t.Fatal(e)
				}
			}
		})
	}
}

func TestForwardLedgerIndependentExits(t *testing.T) {
	series, spots := ledgerSeries(t, "IBIT", "SPY")
	series[7] = changeLedgerDay(t, series[7], func(r *chainRecord) { r.Quotes = r.Quotes[1:] })
	r, err := ReplayForwardLedger(series, spots, money.Int(500), money.Int(0), 2)
	if err != nil || r.Open != 1 || r.Closed != 1 || r.Unresolved != 1 || r.FlattenedAtDTE2 != 1 ||
		r.Realized != money.Int(25) || r.OpenRisk != money.Int(50) || r.Equity != nil || r.Cash != money.Int(475) {
		t.Fatal(err, r)
	}
}

func TestForwardLedgerRejectsUnsafeInputs(t *testing.T) {
	series, spots := ledgerSeries(t, "SPY")
	reject := func(data []Snapshot, dte int) {
		t.Helper()
		if r, err := ReplayForwardLedger(data, spots, money.Int(500), money.Int(0), dte); err == nil || len(r.Sessions) != 0 {
			t.Fatal("accepted invalid tape", r)
		}
	}
	for _, dte := range []int{-1, 0, 1, 14, 45} {
		reject(series, dte)
	}
	a, b := series[0], series[1]
	reject([]Snapshot{a, a}, 2)
	reject([]Snapshot{b, a}, 2)
	reject([]Snapshot{a, series[2]}, 2)
	reject([]Snapshot{ledgerFixture(t, 8, "SPY"), b}, 2)
	reject(series[1:], 2) // less than 14 DTE
	for _, edit := range []func(*chainRecord){
		func(r *chainRecord) { r.Feed = "opra" },
		func(r *chainRecord) { r.Quotes[0].Ask = "0" },
		func(r *chainRecord) { r.Quotes[0].Bid = "1.51" },
		func(r *chainRecord) { r.Quotes[1].Timestamp = r.Date + "T15:14:59Z" },
		func(r *chainRecord) { r.Quotes[0].Symbol = "ABC250221C00100000" },
		func(r *chainRecord) { r.Quotes[0].Symbol = r.Quotes[1].Symbol },
		func(r *chainRecord) { r.Quotes = r.Quotes[:1] },
	} {
		reject([]Snapshot{changeLedgerDay(t, a, edit), b}, 2)
	}
	bad := b
	bad.Name = a.Name
	reject([]Snapshot{a, bad}, 2)
	bad.Data = bytes.Replace(b.Data, []byte("{"), []byte(`{"feed":"indicative",`), 1)
	bad.Name = fmt.Sprintf("%x.json", sha256.Sum256(bad.Data))
	reject([]Snapshot{a, bad}, 2)
	for _, expiry := range []string{"250324", "250325"} {
		edit := func(r *chainRecord) {
			for i := range r.Quotes {
				r.Quotes[i].Symbol = strings.Replace(r.Quotes[i].Symbol, "250221", expiry, 1)
			}
		}
		data := []Snapshot{changeLedgerDay(t, a, edit), changeLedgerDay(t, b, edit)}
		if expiry == "250325" {
			reject(data, 2)
		} else if r, err := ReplayForwardLedger(data, spots, money.Int(500), money.Int(0), 2); err != nil || r.Sessions[0].Events[0].DTE != 45 {
			t.Fatal(err, r)
		}
	}
}

func TestForwardLedgerPutAndExactReserve(t *testing.T) {
	series, spots := ledgerSeries(t, "QQQ")
	spots["QQQ"] = money.Int(104)
	for i := range series {
		series[i] = changeLedgerDay(t, series[i], func(r *chainRecord) {
			long, short := r.Quotes[0], r.Quotes[1]
			short.Symbol, long.Symbol = "QQQ250221P00100000", "QQQ250221P00105000"
			r.Quotes[0], r.Quotes[1] = short, long
		})
	}
	fee := money.MustParse("0.655")
	if _, err := ReplayForwardLedger(series, spots, money.MustParse("52.61999999999999"), fee, 2); err == nil {
		t.Fatal("rounded up insufficient exit reserve")
	}
	r, err := ReplayForwardLedger(series, spots, money.MustParse("52.62"), fee, 2)
	if err != nil || r.Realized != money.MustParse("22.38") || r.Cash != money.Int(75) ||
		r.Sessions[0].Events[0].Long != "QQQ250221P00105000" || r.Sessions[7].Events[0].Short != "QQQ250221P00100000" {
		t.Fatal(err, r)
	}
}

func TestForwardLedgerSignedExit(t *testing.T) {
	series, spots := ledgerSeries(t, "SPY")
	for _, i := range []int{1, 7} {
		series[i] = changeLedgerDay(t, series[i], func(r *chainRecord) {
			r.Quotes[0].Bid, r.Quotes[0].Ask = "1.00", "1.50"
		})
	}
	fee := money.MustParse("0.65")
	r, err := ReplayForwardLedger(series, spots, money.Int(500), fee, 2)
	if err != nil || r.Closed != 1 || r.FlattenedAtDTE2 != 1 || r.Unresolved != 0 ||
		r.Realized != money.MustParse("-57.6") || r.Cash != money.MustParse("442.4") ||
		*r.Sessions[1].Events[0].Unrealized != money.Int(-55) || r.Sessions[7].Events[0].Action != "CLOSE" ||
		*r.Sessions[7].Events[0].LongPrice != money.Int(1) || *r.Sessions[7].Events[0].ShortPrice != money.MustParse("1.05") {
		t.Fatal(err, r)
	}
	r, err = ReplayForwardLedger(series, spots, money.MustParse("57.59"), fee, 2)
	if err != nil || r.Unresolved != 1 || r.Closed != 0 || r.Equity != nil || r.Cash != money.MustParse("6.29") ||
		r.Sessions[7].Events[0].Reason != "insufficient_close_cash" || r.ExitReserve != money.MustParse("1.3") {
		t.Fatal(err, r)
	}
}

func TestForwardLedgerFundDebitFromSameDayCredit(t *testing.T) {
	series, spots := ledgerSeries(t, "IBIT", "SPY")
	series[7] = changeLedgerDay(t, series[7], func(r *chainRecord) {
		r.Quotes[0].Bid, r.Quotes[0].Ask = "1", "1.5"
	})
	// No idle cash. The SPY credit of $75 funds the IBIT closing debit of $5.
	r, err := ReplayForwardLedger(series, spots, money.MustParse("105.2"), money.MustParse("0.65"), 2)
	if err != nil || r.Closed != 2 || r.Unresolved != 0 || r.Cash != money.Int(70) ||
		r.Realized != money.MustParse("-35.2") || r.Sessions[7].Events[0].Root != "SPY" {
		t.Fatal(err, r)
	}
}

func TestForwardLedgerSignedEntry(t *testing.T) {
	series, spots := ledgerSeries(t, "SPY")
	for _, competing := range []bool{false, true} {
		first := changeLedgerDay(t, series[0], func(r *chainRecord) {
			r.Quotes[0].Bid = "1.00"
			if competing {
				stamp := r.Quotes[0].Timestamp
				r.Quotes = append(r.Quotes, chainQuote{"SPY250228C00100000", "1.60", "1.80", stamp},
					chainQuote{"SPY250228C00105000", "1.00", "1.05", stamp})
			}
		})
		r, err := ReplayForwardLedger([]Snapshot{first, series[1]}, spots, money.Int(500), money.MustParse("0.65"), 2)
		if err != nil || r.Open != 1 || r.Unresolved != 0 || r.EntryDebit != money.Int(50) ||
			r.Cash != money.MustParse("448.7") || r.ExitReserve != money.MustParse("1.3") || r.LiveAllocated != "0.00" {
			t.Fatalf("competing=%t: %v %+v", competing, err, r)
		}
		e := r.Sessions[0].Events[0]
		if e.Action != "OPEN" || e.Long != "SPY250221C00100000" || *e.LongPrice != money.MustParse("1.5") ||
			*e.ShortPrice != money.Int(1) || e.Realized != money.MustParse("-1.3") || e.Unrealized == nil ||
			*e.Unrealized != money.Int(-55) || r.EntryDebit.Add(*e.Unrealized) != money.Int(-5) {
			t.Fatal(e)
		}
	}
}

func TestForwardLedgerLatestSession(t *testing.T) {
	days, spots := ledgerSeries(t, "SPY")
	var twice []Snapshot
	for _, day := range days {
		early := changeLedgerDay(t, day, func(r *chainRecord) {
			r.Quotes[0].Ask = "2.25"
		})
		early.At = day.At.Add(-time.Nanosecond)
		twice = append(twice, early, day)
	}
	replay := func(series []Snapshot) ([]byte, error) {
		r, err := ReplayForwardLedger(series, spots, money.Int(500), money.MustParse("0.655"), 2)
		if err != nil {
			return nil, err
		}
		return json.Marshal(r)
	}
	want, err := replay(days)
	if err != nil {
		t.Fatal(err)
	}
	got, err := replay(twice)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatal("latest observations must determine all events and digests", err)
	}
	for _, bad := range [][]Snapshot{twice[:2], {twice[1], twice[0], days[1]}, {days[0], days[0], days[1]}} {
		if _, err := replay(bad); err == nil {
			t.Fatal("accepted ambiguous or incomplete series")
		}
	}
	twice[0].Name = "wrong.json"
	if _, err := replay(twice); err == nil {
		t.Fatal("ignored invalid earlier capture")
	}
}
