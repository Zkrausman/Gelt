package books

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"
	"time"

	"gelt/internal/money"
	"gelt/pkg/rules"
)

func TestMatchedAdverseSlippage(t *testing.T) {
	for _, side := range []string{"buy", "sell"} {
		var m Metrics
		x := Execution{USD: 10050000, Qty: 200000}
		if side == "sell" {
			x.USD = 9950000
		}
		m.match(money.Int(50000), side, x)
		if m.MaxSlipBP != 50 || m.Incomplete {
			t.Fatal(m)
		}
		// A difference smaller than the float spacing at 50000 must still
		// round adverse slippage up to the next whole basis point.
		closePrice := money.MustParse("49999.9999999999999999")
		if side == "sell" {
			closePrice = money.MustParse("50000.0000000000000001")
		}
		m.match(closePrice, side, x)
		if m.MaxSlipBP != 51 || m.Incomplete {
			t.Fatal(m)
		}
		m.match(money.Decimal{}, side, x)
		if !m.Incomplete {
			t.Fatal("missing price treated as zero slippage")
		}
	}
}

func TestAdmissionRequiresQualifiedFreshness(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	a := Allocation{Policy: Policy{Start: start, End: start.Add(120 * time.Hour), MaxAge: 72 * time.Hour, MinTrips: 2},
		Stage: Allocated, Reserved: Ticket, QualifiedAt: start, Paper: Metrics{Trips: 1, LastClosed: start.Add(73 * time.Hour)}}
	at := start.Add(74 * time.Hour)
	if a.admit(at, "buy") {
		t.Fatal("undersampled Paper extended expired admission")
	}
	a.Paper.Trips++
	if !a.admit(at, "buy") {
		t.Fatal("fresh qualifying Paper evidence ignored")
	}
}

func TestPartialExitOnlyAffectsRealizedDrawdown(t *testing.T) {
	p := Policy{Capital: 50_000_000, MinTrips: 1, ReferenceReturnBP: 50, MaxDriftBP: 20, MinReturnBP: 30, MaxDrawdownBP: 200}
	m := Metrics{Trips: 1, ClosedNet: 200000, Net: 100000, Peak: 200000, Drawdown: 100000}
	if reason := m.breach(p); reason != "" {
		t.Fatal("partial sale changed completed return", reason)
	}
	p.MaxDriftBP = 50
	if reason := m.breach(p); reason != "" {
		t.Fatal("partial sale changed minimum return", reason)
	}
	p.MaxDrawdownBP = 10
	if reason := m.breach(p); reason != "drawdown" {
		t.Fatal("partial drawdown missed", reason)
	}
}

func TestDecisionCloseCanonicalJSON(t *testing.T) {
	const prefix = `{"Strategy":"","ConfigSHA256":"","Run":"","Pair":"","Signal":"","InputSHA256":"","Slot":"0001-01-01T00:00:00Z","At":"0001-01-01T00:00:00Z","VirtualSide":"","VirtualQty":0`
	for _, value := range []string{"", "50000", "50000.0000000000000001", "0.000001", "1e-7", "1.23e+21", "1.7976931348623157e+308"} {
		input := prefix
		if value != "" {
			input += `,"Close":` + value
		}
		raw := []byte(input + "}")
		var d Decision
		if err := json.Unmarshal(raw, &d); err != nil {
			t.Fatal(err)
		}
		got, err := json.Marshal(d)
		if err != nil || !bytes.Equal(raw, got) {
			t.Fatalf("close %q changed snapshot to %s (%v)", value, got, err)
		}
	}
}

func TestExactCloseReturnSignal(t *testing.T) {
	packet, err := os.ReadFile("../../pkg/rules/testdata/btc.json")
	if err != nil {
		t.Fatal(err)
	}
	a := Approval{Strategy: "btc.momentum", Packet: packet}
	slot := time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)
	at := slot.Add(time.Second)
	f := Feed{Pair: Pair}
	for i := 0; i <= 24; i++ {
		end := slot.Add(time.Duration(i-24) * time.Hour)
		f.Bars = append(f.Bars, rules.Bar{End: end, KnownAt: end, Close: 100})
	}
	for _, tc := range []struct {
		close float64
		want  string
	}{
		{100, "CASH"}, {102, "HOLD"}, {102.00000000000001, "LONG"}, {0, "GAP"},
	} {
		f.Bars[24].Close = tc.close
		if got := signal(a, f, slot, at); got != tc.want {
			t.Fatalf("close %v got %q, want %q", tc.close, got, tc.want)
		}
	}
	f.Bars[24].Close = 103
	f.Bars[6].KnownAt = at.Add(time.Second)
	if got := signal(a, f, slot, at); got != "GAP" {
		t.Fatalf("late bar: %q", got)
	}
}
