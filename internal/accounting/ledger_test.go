package accounting_test

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"gelt/internal/accounting"
	"gelt/internal/money"
)

func fill(id string, day int, qty, price, fee int64, method accounting.Method) accounting.Fill {
	side := "buy"
	if method != "" {
		side = "sell"
	}
	return accounting.Fill{ID: id, Asset: "BTC", Side: side, At: time.Date(2024, 12, day, 0, 0, 0, 0, time.UTC),
		Quantity: money.Int(qty), Price: money.Int(price), Fee: money.Int(fee), Method: method}
}

func replay(t *testing.T, fills []accounting.Fill, window time.Duration) accounting.Report {
	t.Helper()
	r, err := accounting.Replay("BTC", fills, money.Int(15), window)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func historical() []accounting.Fill {
	return []accounting.Fill{fill("a", 30, 3, 16, 2, ""), fill("b", 31, 2, 20, 0, ""), fill("s", 32, 1, 18, 1, accounting.FIFO), fill("t", 32, 3, 18, 1, accounting.FIFO)}
}

func TestFIFOReconciliation(t *testing.T) {
	fills := historical()
	r := replay(t, fills, 0)
	if !reflect.DeepEqual(r, replay(t, fills, 0)) || len(r.Matches) != 3 || len(r.Open) != 1 || r.Open[0].ID != "b" {
		t.Fatal(r)
	}
	third := money.Int(1).Quo(money.Int(3))
	if r.Matches[0].Basis.String() != "50/3" || r.Matches[0].PnL != third ||
		r.Matches[1].Basis.Add(r.Matches[0].Basis) != money.Int(50) ||
		r.Matches[1].SaleFee != third.Mul(money.Int(2)) || r.Matches[2].SaleFee != third {
		t.Fatal(r.Matches)
	}
	if r.OpenBasis != money.Int(20) || r.Fees != money.Int(4) || !r.Realized.IsZero() || r.Unrealized != money.Int(-5) || r.Reconcile(money.Int(1), money.Int(-5)) != nil {
		t.Fatal(r)
	}
	if len(r.Daily) != 3 || len(r.Annual) != 2 || r.Daily[2].Key != "2025-01-01" || r.Annual[0].Key != "2024" || r.Annual[0].Fees != money.Int(2) || r.Annual[1].Fees != money.Int(2) || r.Daily[2].Gains != third.Mul(money.Int(7)) || r.Annual[1].Losses != third.Mul(money.Int(-7)) || !r.Annual[1].Realized.IsZero() {
		t.Fatal(r)
	}
	if r.Reconcile(money.Int(2), r.TotalPnL) == nil || r.Reconcile(r.Position, money.Int(-4)) == nil {
		t.Fatal("wrong book passed")
	}
	r.Open[0].Quantity = money.Int(2)
	if r.Reconcile(r.Position, r.TotalPnL) == nil {
		t.Fatal("corrupt detail passed")
	}
}

func TestHIFOTiesAndSpecificID(t *testing.T) {
	fills := []accounting.Fill{fill("low", 1, 10, 11, 0, ""), fill("z", 2, 2, 10, 4, ""), fill("a", 2, 1, 12, 0, ""), fill("s", 3, 3, 14, 0, accounting.HIFO)}
	r := replay(t, fills, 0)
	if len(r.Matches) != 2 || r.Matches[0].LotID != "z" || r.Matches[1].LotID != "a" || r.Realized != money.Int(6) {
		t.Fatal(r)
	}
	fills[3].Method = accounting.SpecificID
	fills[3].Selections = []accounting.Selection{{LotID: "a", Quantity: money.Int(1)}, {LotID: "low", Quantity: money.Int(2)}}
	r = replay(t, fills, 0)
	if len(r.Matches) != 2 || r.Matches[0].LotID != "a" || r.Matches[1].LotID != "low" || r.Open[0].Quantity != money.Int(8) || r.Realized != money.Int(8) {
		t.Fatal(r)
	}
	for _, ids := range [][]accounting.Selection{
		nil, {{LotID: "low", Quantity: money.Int(1)}, {LotID: "low", Quantity: money.Int(2)}},
		{{LotID: "missing", Quantity: money.Int(3)}}, {{LotID: "a", Quantity: money.Int(3)}},
		{{LotID: "low", Quantity: money.Int(2)}}, {{LotID: "low", Quantity: money.Int(4)}},
	} {
		fills[3].Selections = ids
		if _, err := accounting.Replay("BTC", fills, money.Int(15), 0); err == nil {
			t.Fatal(ids)
		}
	}
}

func TestHoldingAndReentry(t *testing.T) {
	a := fill("a", 1, 2, 20, 0, "")
	b := fill("b", 2, 1, 15, 0, accounting.FIFO)
	b.At = a.At.AddDate(1, 0, 0)
	c := fill("c", 3, 1, 30, 0, accounting.FIFO)
	c.At = b.At.Add(time.Nanosecond)
	d := fill("d", 4, 1, 15, 0, "")
	d.At = b.At.Add(48 * time.Hour)
	fills := []accounting.Fill{a, b, c, d}
	for _, window := range []time.Duration{0, 48*time.Hour - time.Nanosecond, 48 * time.Hour} {
		r := replay(t, fills, window)
		if r.Matches[0].Holding != "short" || r.Matches[1].Holding != "long" || r.Matches[0].Reentry != (window == 48*time.Hour) || r.Matches[1].Reentry || r.Realized != money.Int(5) {
			t.Fatal(r)
		}
	}
}

func TestInvalidHistory(t *testing.T) {
	a := fill("a", 1, 1, 2, 0, "")
	for _, change := range []func(*accounting.Fill){
		func(f *accounting.Fill) { f.ID = "a" }, func(f *accounting.Fill) { f.Asset = "ETH" },
		func(f *accounting.Fill) { f.Quantity = money.Int(2) }, func(f *accounting.Fill) { f.Fee = money.Int(-1) },
		func(f *accounting.Fill) { f.Price = money.Ratio(math.NaN()) }, func(f *accounting.Fill) { f.At = a.At.Add(-time.Hour) },
		func(f *accounting.Fill) { f.Method = "unknown" },
	} {
		s := fill("s", 2, 1, 3, 0, accounting.FIFO)
		change(&s)
		if _, err := accounting.Replay("BTC", []accounting.Fill{a, s}, money.Int(1), 0); err == nil {
			t.Fatal(s)
		}
	}
}

func TestDisplay(t *testing.T) {
	r := replay(t, historical(), 0)
	var buf bytes.Buffer
	if err := r.WriteCSV(&buf); err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(&buf).ReadAll()
	if err != nil || len(rows) != 4 || len(rows[0]) != 8 || rows[1][0] != "1.000000000000000000 BTC" || rows[1][1] != "12/30/2024" || rows[1][2] != "01/01/2025" || rows[1][3] != "17.000000000000000000" || rows[1][4] != "16.666666666666666667" || rows[1][5] != "" || rows[1][6] != "" || rows[1][7] != "0.333333333333333333" {
		t.Fatal(rows, err)
	}
	f := fill("s", 3, 1, 1, 0, accounting.SpecificID)
	f.Quantity = r.Matches[0].Basis
	f.Selections = []accounting.Selection{{LotID: "a", Quantity: f.Quantity}}
	raw, err := json.Marshal([]any{f, r})
	if err != nil || bytes.Contains(raw, []byte("/")) || !strings.Contains(string(raw), `"basis":"16.666666666666666667"`) || r.Matches[0].Basis.String() != "50/3" {
		t.Fatal(string(raw), err)
	}
}

func TestOpenPurchaseOverlap(t *testing.T) {
	const day = 24 * time.Hour
	original := fill("original", 32, 1, 100, 0, "")
	replacement := fill("replacement", 36, 1, 80, 0, "")
	sale := fill("sale", 41, 1, 90, 0, accounting.FIFO)
	later := fill("later", 52, 1, 80, 0, "")
	fills := []accounting.Fill{original, replacement, sale}
	for _, window := range []time.Duration{0, 5*day - time.Nanosecond, 5 * day, 10 * day} {
		r := replay(t, fills, window)
		if len(r.Matches) != 1 || r.Matches[0].Reentry != (window >= 5*day) || r.Realized != money.Int(-10) || r.OpenBasis != money.Int(80) || r.Position != money.Int(1) {
			t.Fatalf("window %v: %+v", window, r)
		}
	}
	if r := replay(t, append(fills, later), 10*day); !r.Matches[0].Reentry {
		t.Fatal("later buy cleared overlap")
	}
	sale.Quantity = money.Int(2)
	if r := replay(t, []accounting.Fill{original, replacement, sale}, 10*day); r.Matches[0].Reentry || r.Matches[1].Reentry {
		t.Fatal("sale consumed both lots")
	}
	original.Quantity = money.Int(3)
	if r := replay(t, []accounting.Fill{original, sale}, 10*day); r.Matches[0].Reentry {
		t.Fatal("fragment matched its own remaining lot")
	}
}

func TestLedgerFeeOnceAcrossLots(t *testing.T) {
	fills := []accounting.Fill{
		fill("a", 1, 1, 10, 1, ""), fill("b", 2, 2, 10, 1, ""),
		fill("exit", 3, 3, 12, 0, accounting.FIFO),
	}
	fills[2].Fee = money.MustParse("0.01")
	r := replay(t, fills, 0)
	if len(r.Matches) != 2 || !r.Position.IsZero() || r.Fees != money.MustParse("2.01") ||
		r.Matches[0].SaleFee.Add(r.Matches[1].SaleFee) != fills[2].Fee ||
		r.Reconcile(money.Int(0), money.MustParse("3.99")) != nil {
		t.Fatal(r)
	}
}
