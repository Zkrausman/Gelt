//go:build linux

package chaos_soak

import (
	"reflect"
	"slices"
	"testing"

	"gelt/internal/barbell500"
	"gelt/internal/money"
)

func flat699() (barbell500.Tape, barbell500.Tape) {
	etf, crypto := tapes687()
	for _, tape := range []barbell500.Tape{etf, crypto} {
		for _, rows := range tape.Bars {
			for _, row := range rows {
				row[0], row[1] = "100", "100"
			}
		}
	}
	return etf, crypto
}

type replay699 func(barbell500.Tape, barbell500.Tape, barbell500.Mode) (barbell500.Result, error)

func runs699(t *testing.T, replay replay699, etf, crypto barbell500.Tape, mode barbell500.Mode, sides int) []barbell500.Run {
	t.Helper()
	result, err := replay(etf, crypto, mode)
	if err != nil || !result.Tier3Locked || result.Route != "ROUTE_SHADOW_ONLY" || result.Source != "synthetic" || len(result.Runs) != 3 {
		t.Fatalf("mode %d: %v %+v", mode, err, result)
	}
	for j, run := range result.Runs {
		if run.Stress != int64(j+1) || run.Dust != 0 || run.Sides != [2]int{0, sides} || run.Switches != run.Sides {
			t.Fatalf("mode %d, want %d crypto sides: %+v", mode, sides, run)
		}
	}
	return result.Runs
}

func TestVolCap699CrashRecovery(t *testing.T) {
	fixture := func() (barbell500.Tape, barbell500.Tape) {
		etf, crypto := flat699()
		btc := crypto.Bars["BTC/USD"]
		btc[55][1] = "105"              // quiet breakout enters at open 56
		btc[56][1] = "50"               // crash forces an exit at open 57
		btc[57] = []string{"90", "110"} // +120% rebound breaks out above the cap
		btc[58][1] = "49"
		return etf, crypto
	}
	for _, mode := range []barbell500.Mode{barbell500.Audit, barbell500.EnforceBreaker} {
		etf, crypto := fixture()
		wantETF, wantCrypto := fixture()
		before := runs699(t, barbell500.ReplayWithMode, etf, crypto, mode, 4)
		capped := runs699(t, barbell500.ReplayWithVolCap, etf, crypto, mode, 2)
		if !reflect.DeepEqual(etf, wantETF) || !reflect.DeepEqual(crypto, wantCrypto) {
			t.Fatal("replay mutated the shared tapes")
		}
		after := runs699(t, barbell500.ReplayWithMode, etf, crypto, mode, 4)
		if !reflect.DeepEqual(before, after) {
			t.Fatal("capped replay changed subsequent default results")
		}
		for j, run := range capped {
			// Only the first trip (100 to 90) survives. A delayed exit
			// would fill at 100, even if the side count were unchanged.
			proceeds := money.Int(225).Mul(money.Int(90)).Quo(money.Int(100)).
				Mul(money.Int(10000 - 25*run.Stress)).Quo(money.Int(10000 + 15*run.Stress))
			if run.Halted || before[j].Halted || run.Final != money.Int(275).Add(proceeds) || before[j].Final.Cmp(run.Final) >= 0 {
				t.Fatalf("incorrect crash exit or rebound veto: %+v vs %+v", run, before[j])
			}
		}
	}
}

func TestVolCap699Boundary(t *testing.T) {
	// Open 56 is the first possible entry. Its 20 prior returns alternate
	// zero and +8%, giving exactly 4% population deviation.
	for _, tc := range []struct {
		last  string
		sides int
	}{
		{"215.892499727278669824", 0},
		{"215.892499727278669823", 2},
	} {
		etf, crypto := flat699()
		btc := crypto.Bars["BTC/USD"]
		price := money.Int(100)
		for j := 35; j < 55; j++ {
			if j > 35 && (j-35)%2 == 0 {
				price = price.Mul(money.MustParse("1.08"))
			}
			btc[j][1] = price.String()
		}
		btc[55][1] = tc.last
		btc[56][1] = "99"
		for _, mode := range []barbell500.Mode{barbell500.Audit, barbell500.EnforceBreaker} {
			plain := runs699(t, barbell500.ReplayWithMode, etf, crypto, mode, 2)
			capped := runs699(t, barbell500.ReplayWithVolCap, etf, crypto, mode, tc.sides)
			for j, run := range capped {
				if tc.sides == 0 && (run.Final != money.Int(500) || !run.Fees[1].IsZero()) ||
					tc.sides == 2 && !reflect.DeepEqual(run, plain[j]) {
					t.Fatalf("last close %s: %+v", tc.last, run)
				}
			}
		}
	}
}

func TestVolCap699InvalidBars(t *testing.T) {
	for _, fault := range []string{"gap", "stale", "0", "-1", "NaN", "1e2"} {
		t.Run(fault, func(t *testing.T) {
			etf, crypto := flat699()
			crypto.Bars["BTC/USD"][55][1] = "105"
			switch fault {
			case "gap":
				crypto.Sessions = slices.Delete(crypto.Sessions, 45, 46)
				for s, rows := range crypto.Bars {
					crypto.Bars[s] = slices.Delete(rows, 45, 46)
				}
			case "stale":
				crypto.Sessions[45] = crypto.Sessions[44]
			default:
				crypto.Bars["BTC/USD"][45][1] = fault
			}
			for _, mode := range []barbell500.Mode{barbell500.Audit, barbell500.EnforceBreaker} {
				for name, replay := range map[string]replay699{"default": barbell500.ReplayWithMode, "capped": barbell500.ReplayWithVolCap} {
					if result, err := replay(etf, crypto, mode); err == nil || !reflect.DeepEqual(result, barbell500.Result{}) {
						t.Fatalf("%s mode %d published invalid replay: %v %+v", name, mode, err, result)
					}
				}
			}
		})
	}
}

func TestVolCap699PermanentHalt(t *testing.T) {
	etf, crypto := flat699()
	btc := crypto.Bars["BTC/USD"]
	btc[55][1] = "105"
	btc[57][0] = "50"                      // held at breach, no close-based stop
	btc[58][1] = "99"                      // recovered open, normal exit would be one day later
	crypto.Bars["ETH/USD"][100][1] = "105" // quiet entry after recovery
	for name, replay := range map[string]replay699{"default": barbell500.ReplayWithMode, "capped": barbell500.ReplayWithVolCap} {
		t.Run(name, func(t *testing.T) {
			audit := runs699(t, replay, etf, crypto, barbell500.Audit, 4)
			enforced := runs699(t, replay, etf, crypto, barbell500.EnforceBreaker, 2)
			for j, run := range enforced {
				if !run.Halted || audit[j].Halted || len(audit[j].Flattened) != 0 ||
					!slices.Equal(run.Hard, []string{"2023-05-01"}) || !slices.Equal(run.Peak, run.Hard) ||
					len(run.Flattened) != 1 || run.Flattened["BTC/USD"] != "2023-05-02" ||
					run.Final.Cmp(money.Int(425)) <= 0 {
					t.Fatalf("permanent halt or next-open liquidation: %+v vs %+v", run, audit[j])
				}
			}
		})
	}
}
