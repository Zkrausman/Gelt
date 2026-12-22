package accounting_test

import (
	"reflect"
	"testing"
	"time"

	"gelt/internal/accounting"
	"gelt/internal/money"
)

func TestEdgeLedgerAdmission(t *testing.T) {
	zero := money.Int(0)
	empty, err := accounting.Replay("BTC", nil, zero, 0)
	if err != nil || !reflect.DeepEqual(empty, accounting.Report{Asset: "BTC"}) || empty.Reconcile(zero, zero) != nil {
		t.Fatal(empty, err)
	}
	first := fill("first", 1, 1, 10, 0, "")
	second := fill("second", 1, 1, 20, 0, "")
	sale := fill("sale", 1, 1, 15, 0, accounting.FIFO)
	// Tied timestamps preserve input order, even when IDs sort differently.
	r := replay(t, []accounting.Fill{second, first, sale}, 0)
	if len(r.Matches) != 1 || r.Matches[0].LotID != "second" || r.Realized != money.Int(-5) {
		t.Fatal(r)
	}
	earlier := sale
	earlier.At = first.At.Add(-time.Nanosecond)
	for _, tc := range []struct {
		name  string
		fills []accounting.Fill
	}{
		{"duplicate", []accounting.Fill{first, sale, fill("first", 2, 1, 10, 0, "")}},
		{"out_of_order", []accounting.Fill{first, earlier}},
		{"zero_quantity", []accounting.Fill{first, fill("zero", 2, 0, 10, 0, "")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := accounting.Replay("BTC", tc.fills, money.Int(15), 0)
			if err == nil || !reflect.DeepEqual(got, accounting.Report{}) {
				t.Fatal("expected rejection without partial history", got, err)
			}
		})
	}
}

func TestEdgePartialLotConservation(t *testing.T) {
	// A $31 acquisition, then net proceeds of $14, $9 and $11.
	fills := []accounting.Fill{
		fill("lot", 1, 3, 10, 1, ""),
		fill("a", 2, 1, 15, 1, accounting.FIFO),
		fill("b", 3, 1, 9, 0, accounting.FIFO),
		fill("c", 4, 1, 12, 1, accounting.FIFO),
	}
	for sold, want := range []struct{ realizedThirds, total, fees int64 }{{0, 14, 1}, {11, 13, 2}, {7, 7, 2}, {9, 3, 3}} {
		r := replay(t, fills[:sold+1], 0)
		remaining := money.Int(int64(3 - sold))
		if len(r.Matches) != sold || r.Reconcile(remaining, money.Int(want.total)) != nil ||
			r.Fees != money.Int(want.fees) || r.Realized.Mul(money.Int(3)) != money.Int(want.realizedThirds) {
			t.Fatalf("after %d sales: %+v", sold, r)
		}
		basis := r.OpenBasis
		for i, m := range r.Matches {
			if m.LotID != "lot" || m.SaleID != fills[i+1].ID || m.Quantity != money.Int(1) || m.Basis.String() != "31/3" || m.SaleFee != fills[i+1].Fee {
				t.Fatal(m)
			}
			basis = basis.Add(m.Basis)
		}
		if basis != money.Int(31) || r.Realized.Add(r.Unrealized) != money.Int(want.total) {
			t.Fatal("basis or PnL drift", r)
		}
	}
}
