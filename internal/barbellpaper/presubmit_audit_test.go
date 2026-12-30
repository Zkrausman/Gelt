package barbellpaper

import (
	"slices"
	"testing"
	"time"
)

func presubmitFixture() presubmitBatch {
	at, _ := time.Parse(time.RFC3339, openTime)
	return presubmitBatch{
		Schema: "gelt.synthetic.presubmit.v1", Locked: true, At: at, Cash: "500.00",
		Positions: []position{{"BTC/USD", OwnerBTCFloor, OwnerBTCFloor, "100000.000000000"}},
		Book: collars{MaxAgeMS: 1000, Quotes: []quote{
			touch("GLD", "99.9", "100"), touch("BTC/USD", "99990", "100000"),
		}},
		Orders: []presubmitOrder{{"GLD", "buy", "2.250000000"}, {"BTC/USD", "buy", "0.002250000"}},
	}
}

func checkPresubmit(t *testing.T, b presubmitBatch, want PresubmitVerdict, exits ...string) PresubmitAudit {
	t.Helper()
	r, err := AuditPresubmit(encoded(t, b))
	if err != nil || r.Verdict != want || !r.Locked || !slices.Equal(r.PriorityExits, exits) {
		t.Fatalf("want %s exits %v, got %+v, %v", want, exits, r, err)
	}
	return r
}

func TestPresubmitBudget(t *testing.T) {
	b := presubmitFixture()
	checkPresubmit(t, b, ApproveDryRun)
	b.Cash = "499.999999999999999999"
	checkPresubmit(t, b, ReserveCashBreach)
	slices.Reverse(b.Orders)
	checkPresubmit(t, b, ReserveCashBreach)
	for _, i := range []int{0, 1} {
		b = presubmitFixture()
		b.Orders = b.Orders[i : i+1]
		b.Book.Quotes[i].Ask += ".000000001"
		checkPresubmit(t, b, ReserveCashBreach)
	}

	// A second symbol in the same sleeve shares its cap.
	b = presubmitFixture()
	b.Orders[0].Qty = "1.250000000"
	b.Orders[1] = presubmitOrder{"TLT", "buy", "1.000000001"}
	b.Book.Quotes[1] = touch("TLT", "99.9", "100")
	checkPresubmit(t, b, ReserveCashBreach)
	b.Positions = append(b.Positions, position{"TLT", "1.000000001", "1.000000001", "100.000000000"})
	b.Orders = b.Orders[:1]
	checkPresubmit(t, b, ReserveCashBreach)
	b.Orders = append(b.Orders, presubmitOrder{"TLT", "sell", "1.000000001"})
	checkPresubmit(t, b, ReserveCashBreach)

	// The proposed BTC exit does not fund the GLD buy.
	b = presubmitFixture()
	b.Positions[0] = position{"BTC/USD", "0.002457247", "0.002457247", "100000.000000000"}
	b.Orders[1].Side = "sell"
	b.Cash = "274.999999999"
	checkPresubmit(t, b, ReserveCashBreach, "BTC/USD")
	b.Cash = "275.00"
	checkPresubmit(t, b, ApproveDryRun, "BTC/USD")
}

func TestPresubmitOwnerAndDust(t *testing.T) {
	b := presubmitFixture()
	b.Orders = []presubmitOrder{{"BTC/USD", "sell", "0.000100000"}}
	b.Positions[0] = position{"BTC/USD", "0.000407247", "0.000407247", "100000.000000000"}
	b.Book.Quotes[1] = touch("BTC/USD", "100000", "100001")
	checkPresubmit(t, b, ApproveDryRun)
	b.Orders[0].Qty = "0.000100001"
	checkPresubmit(t, b, StrandedCryptoDust)
	b.Orders[0].Qty = "0.000099999"
	checkPresubmit(t, b, StrandedCryptoDust)
	b.Orders[0].Qty = "0.000200000"
	checkPresubmit(t, b, ApproveDryRun, "BTC/USD")
	b.Positions[0].Qty = "0.000407247001"
	checkPresubmit(t, b, StrandedCryptoDust)
	b.Orders[0].Qty = "0.000200001"
	checkPresubmit(t, b, OwnerBTCFloorBreach)
	b.Positions[0].Qty = "0.000407248"
	checkPresubmit(t, b, OwnerBTCFloorBreach) // enough total, insufficient available
	b = presubmitFixture()
	b.Positions[0].Available = "0.000207246"
	checkPresubmit(t, b, OwnerBTCFloorBreach)
	b.Positions = []position{}
	checkPresubmit(t, b, OwnerBTCFloorBreach)
	b = presubmitFixture()
	b.Orders[1].Qty = "0.000100000"
	checkPresubmit(t, b, StrandedCryptoDust) // ask value $10, exit bid $9.999
}

func TestPresubmitOffHoursLatch(t *testing.T) {
	b := presubmitFixture()
	b.At = b.At.Add(8 * time.Hour)
	b.Cash = "325.00"
	b.Positions = append(b.Positions, position{"GLD", "1.000000000", "1.000000000", "100.000000000"})
	b.Orders = []presubmitOrder{}
	r := checkPresubmit(t, b, BreakerLatched, "GLD")
	if !r.Latched {
		t.Fatal("missed exact off-hours breach")
	}
	b.At = b.At.Add(16 * time.Hour)
	b.Cash = "360.00"
	b.Latched = r.Latched
	b.Orders = []presubmitOrder{{"GLD", "sell", "1.000000000"}, {"BTC/USD", "buy", "0.002000000"}}
	b.Book.Quotes[0] = touch("GLD", "70", "110")
	b.Book.Quotes[0].At = b.At.Format(time.RFC3339)
	if !checkPresubmit(t, b, BreakerLatched, "GLD").Latched {
		t.Fatal("rebound cleared latch")
	}
	b.Latched = false
	b.Cash = "325.000000000000000001"
	b.Orders = b.Orders[:1]
	if checkPresubmit(t, b, ApproveDryRun, "GLD").Latched {
		t.Fatal("rounded into breaker")
	}
	b.Cash = "324.999999999999999999"
	checkPresubmit(t, b, BreakerLatched, "GLD")
	b.Locked = false
	checkPresubmit(t, b, Tier3UnlockedRefused)
}

func TestPresubmitFloorRefusalPreservesBreakerExit(t *testing.T) {
	b := presubmitFixture()
	b.At = b.At.Add(7*time.Hour + 30*time.Minute)
	b.Cash = "325.00"
	b.Positions = append(b.Positions, position{"GLD", "1.000000000", "1.000000000", "100.000000000"})
	b.Book.Quotes = []quote{}
	b.Orders = []presubmitOrder{{"BTC/USD", "sell", "0.000000001"}}
	if !checkPresubmit(t, b, OwnerBTCFloorBreach, "GLD").Latched {
		t.Fatal("attempted floor sale lost the stop")
	}
	b.Positions = b.Positions[1:]
	b.Orders = []presubmitOrder{}
	if !checkPresubmit(t, b, OwnerBTCFloorBreach, "GLD").Latched {
		t.Fatal("missing custody lost the stop")
	}
}

func TestPresubmitRoutineBook(t *testing.T) {
	b := presubmitFixture()
	b.Orders = b.Orders[:1]
	b.Orders[0].Qty = "2.000000000"
	b.Book.Quotes[0] = touch("GLD", "99.9", "100.1")
	b.Book.Quotes[0].At = b.At.Add(-time.Second).Format(time.RFC3339)
	checkPresubmit(t, b, ApproveDryRun) // inclusive age and exactly 20 bps
	b.Book.Quotes[0].Ask = "100.100000001"
	checkPresubmit(t, b, WideSpreadDeferred)
	b.Book.Quotes[1].At = b.At.Add(-time.Second - time.Nanosecond).Format(time.RFC3339Nano)
	checkPresubmit(t, b, StaleQuote) // unused row
	b.Book.Quotes[1].At = b.At.Add(time.Nanosecond).Format(time.RFC3339Nano)
	checkPresubmit(t, b, StaleQuote)
	b.Book.Quotes = []quote{}
	checkPresubmit(t, b, StaleQuote)

	b.Positions = append(b.Positions, position{"GLD", "2.000000000", "2.000000000", "100.000000000"})
	b.Orders[0].Side = "sell"
	checkPresubmit(t, b, ApproveDryRun, "GLD")
	b.Book.Quotes = []quote{touch("GLD", "80", "120"), touch("ETH/USD", "90", "100")}
	b.Orders = append(b.Orders, presubmitOrder{"ETH/USD", "buy", "2.000000000"})
	checkPresubmit(t, b, WideSpreadDeferred, "GLD")
	b.Book.Quotes[1].At = ""
	checkPresubmit(t, b, StaleQuote, "GLD")
	b.Orders = b.Orders[:1]
	b.Book.Quotes = b.Book.Quotes[:1]
	b.Orders[0].Qty = "1.000000000"
	checkPresubmit(t, b, WideSpreadDeferred) // a trim is never an emergency
}

func TestPresubmitMalformed(t *testing.T) {
	for _, mutate := range []func(*presubmitBatch){
		func(b *presubmitBatch) { b.Orders = nil },
		func(b *presubmitBatch) { b.Orders = []presubmitOrder{} },
		func(b *presubmitBatch) { b.Orders[1] = b.Orders[0] },
		func(b *presubmitBatch) { b.Orders[0].Qty = "0.000000000" },
		func(b *presubmitBatch) { b.Orders[0].Qty = "0.999999999" },
		func(b *presubmitBatch) { b.Orders[0].Qty = "1e+0" },
		func(b *presubmitBatch) { b.Orders[0].Side = "short" },
		func(b *presubmitBatch) { b.Orders[0].Side = "sell" },
		func(b *presubmitBatch) { b.Orders[0].Symbol = "SPY" },
		func(b *presubmitBatch) { b.Book.Quotes[1] = b.Book.Quotes[0] },
		func(b *presubmitBatch) { b.Book.MaxAgeMS = 60001 },
		func(b *presubmitBatch) {
			b.At = b.At.Add(8 * time.Hour)
			for i := range b.Book.Quotes {
				b.Book.Quotes[i].At = b.At.Format(time.RFC3339)
			}
		},
	} {
		b := presubmitFixture()
		mutate(&b)
		if r, err := AuditPresubmit(encoded(t, b)); err == nil || r.Verdict != "" {
			t.Fatal(b, r, err)
		}
	}
}
