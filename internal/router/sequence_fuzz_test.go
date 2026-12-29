package router

import (
	"reflect"
	"testing"

	"gelt/internal/lifecycle"
	"gelt/internal/money"
)

func TestSequenceAuditThousand(t *testing.T) {
	got, err := AuditSequences(849, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if got.Count != 1000 || got.Seed != 849 || got.CoreBars != 9999 ||
		got.CapitalBars != 6000 || got.Flattened != 2000 || got.Recoveries != 2000 ||
		got.Rotations != 1000 || got.Breakers != 1000 || got.Stale != 1655 ||
		got.MaxFunded != 2 || got.LiveAllocated != "0.00" || got.OptionsUnlock != "2500.00" ||
		got.Floor != "0.000207247" || got.Reserve != "50.00" || !got.Locked || got.Route != "ROUTE_SHADOW_ONLY" ||
		got.Qualification != "NOT_QUALIFIED" || got.Violations != 0 {
		t.Fatalf("incomplete evidence: %+v", got)
	}
	t.Logf("%+v", got)
}

func TestSequenceInvalidRanges(t *testing.T) {
	for _, c := range []struct {
		seed  uint64
		count int
	}{{0, -1}, {0, 0}, {0, MaxAuditSequences + 1}, {^uint64(0), 2}} {
		if r, err := AuditSequences(c.seed, c.count); err == nil || r != (SequenceReport{}) {
			t.Fatal(c, r, err)
		}
	}
}

func TestSequenceRejectsFalseRecovery(t *testing.T) {
	for _, bad := range []lifecycle.CappedCoreGate{
		{Eligible: true, Healthy: 1, ExitKey: "2"},
		{Healthy: 2, ExitKey: "2"},
		{Healthy: 1, ExitKey: "1"},
	} {
		a := sequenceAudit{floor: money.MustParse(OwnerBTCFloor), observations: map[byte]lifecycle.Receipt{},
			gates: map[string]gateStep{"hfh": {receipt: lifecycle.Receipt{ID: cappedLead, Key: "3"}, gate: bad}}}
		if err := a.core("hfhh", money.MustParse("0.0025")); err == nil || a.report.CoreBars != 2 {
			t.Fatal("accepted corrupt gate or failed before injection", bad, err)
		}
	}
}

func TestSequenceRejectsDamagedBook(t *testing.T) {
	path := rotation{out: 1, waiting: 0, shock: 'd'}
	a := sequenceAudit{profile: lifecycle.Small500(), floor: money.MustParse(OwnerBTCFloor),
		observations: map[byte]lifecycle.Receipt{'d': {Reason: "DRAWDOWN_BREACH"}}, books: map[rotation][]PaperClose{}}
	if err := a.capital(path); err != nil {
		t.Fatal(err)
	}
	closes := a.books[path]
	closes[0].Risk.Cash = money.MustParse("49.999999999999999999")
	closes[1].Inventory["BTC"] = money.MustParse("0.00270724699999999999")
	closes[2].Sleeves["b"] = closes[0].Sleeves["b"]
	closes[3].Risk.OptionsLock = ""
	closes[4].Risk.Halted = false
	closes[5].Sleeves["a"] = closes[2].Sleeves["a"]
	for i, close := range closes {
		price := money.Int(90000)
		if i == 3 {
			price = money.MustParse("75000.000000000001")
		}
		if err := a.checkClose(path, i, price, close); err == nil {
			t.Fatal("missed damaged bar", i)
		}
	}
}

func FuzzSequenceAudit(f *testing.F) {
	for _, seed := range []uint64{0, 1, 849, ^uint64(0)} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, seed uint64) {
		r, err := AuditSequences(seed, 1)
		if err != nil || r.Seed != seed || r.Count != 1 || r.Violations != 0 || r.Flattened != 2 ||
			r.Recoveries != 2 || r.MaxFunded != 2 || r.Breakers != 1 || !r.Locked || r.LiveAllocated != "0.00" {
			t.Fatal(seed, r, err)
		}
	})
}

// Replaying one seed must produce exactly the same settled book as a
// batch that shares the opening, other shock codes or the breaker prefix.
func TestSequenceSharedClosesMatchFreshBooks(t *testing.T) {
	newAudit := func() sequenceAudit {
		return sequenceAudit{profile: lifecycle.Small500(), floor: money.MustParse(OwnerBTCFloor),
			observations: map[byte]lifecycle.Receipt{'d': {Reason: "DRAWDOWN_BREACH"}, 'c': {Reason: "ALPHA_DECAY"}},
			books:        make(map[rotation][]PaperClose)}
	}
	batch := newAudit()
	for _, shock := range []byte{'d', 'c'} {
		for _, out := range []int{1, 2} {
			for _, below := range []bool{false, true} {
				path := rotation{out: out, waiting: 0, shock: shock, below: below}
				fresh := newAudit()
				if err := batch.capital(path); err != nil {
					t.Fatal(path, err)
				}
				if err := fresh.capital(path); err != nil || !reflect.DeepEqual(fresh.books[path], batch.books[path]) {
					t.Fatal("shared transition changed replay", path, err)
				}
			}
		}
	}
}
