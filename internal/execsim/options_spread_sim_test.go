package execsim

import "testing"

func spreadExample() OptionsSpreadFixture {
	return OptionsSpreadFixture{
		Synthetic: true, Tier3Locked: true, ShadowOnly: true, OptionsLiveUnlockUSD: "2500.00",
		LongOCC: "SPY250221C00100000", ShortOCC: "SPY250221C00105000",
		Contracts: 2, CloseDTE: 2, Commission: "0.65", Regulatory: "0.0275",
		Frames: []OptionsSpreadFrame{
			{"2025-02-07", "1.95", "2.05", "1", "1.1"},
			{"2025-02-18", "2.1", "2.3", "1", "1.1"},
			{"2025-02-19", "2.4", "2.6", "1.1", "1.2"},
			{"2025-02-20", "3.5", "3.6", "1", "1.1"},
		},
	}
}

func TestOptionsSpreadNatural(t *testing.T) {
	for _, put := range []bool{false, true} {
		f := spreadExample()
		if put {
			f.LongOCC, f.ShortOCC = "IBIT250221P00105000", "IBIT250221P00100000"
			f.Frames[0].Date = "2025-01-07"
		}
		r, err := SimulateOptionsSpread(f)
		if err != nil || !r.ShadowOnly || !r.Tier3Locked || !r.Synthetic || r.OptionsLiveUnlockUSD != "2500.00" ||
			r.LongOCC != f.LongOCC || r.ShortOCC != f.ShortOCC || r.CloseReason != "CLOSE_DTE" ||
			r.Entry != (SpreadExecution{f.Frames[0].Date, map[bool]int{true: 45, false: 14}[put], "2.05", "1", "210"}) ||
			r.Exit != (SpreadExecution{"2025-02-19", 2, "2.4", "1.2", "240"}) || r.GrossPnL != "30" {
			t.Fatal(err, r)
		}
		want := [3]SpreadFeeTier{
			{1, "5.2", "0.22", "5.42", "215.42", "784.58", "24.58"},
			{2, "10.4", "0.44", "10.84", "220.84", "779.16", "19.16"},
			{3, "15.6", "0.66", "16.26", "226.26", "773.74", "13.74"},
		}
		if r.Tiers != want {
			t.Fatal(r.Tiers)
		}
		f.Frames = f.Frames[:2]
		r, err = SimulateOptionsSpread(f)
		if err != nil || r.CloseReason != "END_OF_FIXTURE" || r.Exit.DTE != 3 || r.Tiers[0].NetPnL != "-15.42" {
			t.Fatal(r, err)
		}
		f.CloseDTE = 3
		r, err = SimulateOptionsSpread(f)
		if err != nil || r.CloseReason != "CLOSE_DTE" || r.Exit.DTE != 3 {
			t.Fatal(r, err)
		}
	}
}

func TestOptionsSpreadNegativeClose(t *testing.T) {
	f := spreadExample()
	f.Frames[2] = OptionsSpreadFrame{"2025-02-19", "1.1", "1.3", "1", "1.2"}
	r, err := SimulateOptionsSpread(f)
	if err != nil || r.Exit.TotalUSD != "-20" || r.GrossPnL != "-230" ||
		r.Tiers[0].NetPnL != "-235.42" || r.Tiers[0].MaxLoss != "235.42" ||
		r.Tiers[0].MaxProfit != "784.58" || r.Tiers[2].NetPnL != "-246.26" {
		t.Fatal(err, r)
	}
	// Even a paid close must fit the shadow ceiling at 3x.
	f.Frames[2].LongBid = "1.08"
	if _, err := SimulateOptionsSpread(f); err == nil {
		t.Fatal("ignored the cost of crossing on exit")
	}
}

func TestOptionsSpreadExactBounds(t *testing.T) {
	f := spreadExample()
	f.Frames[0] = OptionsSpreadFrame{"2025-02-07", "1.5", "2", "0.75", "1"}
	f.Frames[2] = OptionsSpreadFrame{"2025-02-19", "1.1", "1.2", "1", "1.1"}
	f.Commission, f.Regulatory = "0", "0"
	r, err := SimulateOptionsSpread(f)
	if err != nil || r.Tiers[2].MaxLoss != "250" || r.Tiers[2].NetPnL != "-250" {
		t.Fatal(r, err)
	}
	f.Regulatory = "0.000000000001"
	if _, err := SimulateOptionsSpread(f); err == nil {
		t.Fatal("ignored sub-cent fees over cap")
	}
	f.Contracts = 1
	r, err = SimulateOptionsSpread(f)
	if err != nil || r.Tiers[2].NetPnL != "-125.000000000012" {
		t.Fatal(r, err)
	}
	// One and two times fit, three times exceeds the reserve.
	f.Contracts = 2
	f.Frames[0].ShortBid = "0.85"
	f.Commission = "1"
	if _, err := SimulateOptionsSpread(f); err == nil {
		t.Fatal("ignored third tier")
	}
}

func TestOptionsSpreadReject(t *testing.T) {
	for name, mutate := range map[string]func(*OptionsSpreadFixture){
		"live":               func(f *OptionsSpreadFixture) { f.ShadowOnly = false },
		"unlock":             func(f *OptionsSpreadFixture) { f.OptionsLiveUnlockUSD = "2499.99" },
		"tier":               func(f *OptionsSpreadFixture) { f.Tier3Locked = false },
		"real":               func(f *OptionsSpreadFixture) { f.Synthetic = false },
		"uncovered":          func(f *OptionsSpreadFixture) { f.LongOCC = "" },
		"wrong root":         func(f *OptionsSpreadFixture) { f.ShortOCC = "QQQ250221C00105000" },
		"wrong expiry":       func(f *OptionsSpreadFixture) { f.ShortOCC = "SPY250222C00105000" },
		"wrong right":        func(f *OptionsSpreadFixture) { f.ShortOCC = "SPY250221P00105000" },
		"same strike":        func(f *OptionsSpreadFixture) { f.ShortOCC = f.LongOCC },
		"credit call":        func(f *OptionsSpreadFixture) { f.ShortOCC = "SPY250221C00095000" },
		"credit put":         func(f *OptionsSpreadFixture) { f.LongOCC, f.ShortOCC = "SPY250221P00100000", "SPY250221P00105000" },
		"zero contracts":     func(f *OptionsSpreadFixture) { f.Contracts = 0 },
		"nonpositive debit":  func(f *OptionsSpreadFixture) { f.Frames[0] = OptionsSpreadFrame{"2025-02-07", "1", "1", "1", "1"} },
		"debit equals width": func(f *OptionsSpreadFixture) { f.ShortOCC = "SPY250221C00101050"; f.Frames = f.Frames[:2] },
		"over width":         func(f *OptionsSpreadFixture) { f.Frames[2].LongBid, f.Frames[2].LongAsk = "6.21", "6.22" },
		"inverted vertical":  func(f *OptionsSpreadFixture) { f.Frames[2].LongBid, f.Frames[2].LongAsk = "1", "1.09" },
		"too short":          func(f *OptionsSpreadFixture) { f.Frames[0].Date = "2025-02-08" },
		"too long":           func(f *OptionsSpreadFixture) { f.Frames[0].Date = "2025-01-06" },
		"late flatten":       func(f *OptionsSpreadFixture) { f.CloseDTE = 1 },
		"entry due":          func(f *OptionsSpreadFixture) { f.CloseDTE = 14 },
		"skipped close":      func(f *OptionsSpreadFixture) { f.Frames = append(f.Frames[:2], f.Frames[3]) },
		"no exit":            func(f *OptionsSpreadFixture) { f.Frames = f.Frames[:1] },
		"duplicate":          func(f *OptionsSpreadFixture) { f.Frames[2] = f.Frames[1] },
		"expired":            func(f *OptionsSpreadFixture) { f.Frames[3].Date = "2025-02-21" },
		"zero bid":           func(f *OptionsSpreadFixture) { f.Frames[0].ShortBid = "0" },
		"exit inversion":     func(f *OptionsSpreadFixture) { f.Frames[2].LongAsk = "2.39" },
		"wide relative": func(f *OptionsSpreadFixture) {
			f.Frames[0].ShortBid, f.Frames[0].ShortAsk = "0.749999999999", "1"
			f.Contracts = 1
		},
		"wide absolute": func(f *OptionsSpreadFixture) { f.Frames[2].LongAsk = "2.900000000001" },
		"bad tail":      func(f *OptionsSpreadFixture) { f.Frames[3].LongBid = "0" },
		"negative fee":  func(f *OptionsSpreadFixture) { f.Commission = "-0.1" },
		"invalid fee":   func(f *OptionsSpreadFixture) { f.Regulatory = "1/2" },
	} {
		t.Run(name, func(t *testing.T) {
			f := spreadExample()
			mutate(&f)
			if r, err := SimulateOptionsSpread(f); err == nil || r != (OptionsSpreadReport{}) {
				t.Fatal(r, err)
			}
		})
	}
}
