//go:build linux

package chaos_soak

import (
	"bytes"
	"encoding/json"
	"reflect"
	"slices"
	"testing"
	"time"

	"gelt/internal/barbell500"
	"gelt/internal/money"
)

// GLD and BTC fill together at Monday's 100 open. Both close at 105.
// At Tuesday's open BTC gaps down exactly 40% and GLD gaps down 60%.
// Keep both signals positive through Tuesday's close so normal exits
// cannot impersonate forced sales. Wednesday is worse, Thursday recovers.
func gapTapes723() (barbell500.Tape, barbell500.Tape) {
	e, c := flat699()
	for _, leg := range []struct {
		tape                      barbell500.Tape
		symbol, signal, gap, exit string
	}{
		{e, "GLD", "2023-05-05", "42", "40"},
		{c, "BTC/USD", "2023-05-07", "63", "62"},
	} {
		rows := leg.tape.Bars[leg.symbol]
		for i, ts := range leg.tape.Sessions {
			switch time.Unix(ts, 0).UTC().Format(time.DateOnly) {
			case leg.signal, "2023-05-08":
				rows[i][1] = "105"
			case "2023-05-09":
				rows[i] = []string{leg.gap, "105"}
			case "2023-05-10":
				rows[i] = []string{leg.exit, "99"}
			case "2023-05-11":
				rows[i][0] = "140"
			}
		}
	}
	// A separate late breakout tests whether the halt survives recovery.
	c.Bars["ETH/USD"][200][1] = "105"
	c.Bars["ETH/USD"][201][1] = "99"
	return e, c
}

func gapRun723(t *testing.T, mode barbell500.Mode) barbell500.Result {
	t.Helper()
	e, c := gapTapes723()
	r, err := barbell500.ReplayWithSPYScale(e, c, mode)
	if err != nil || !r.Tier3Locked || r.Route != "ROUTE_SHADOW_ONLY" ||
		r.Source != "synthetic" || r.MinHoldSessions != 1 || len(r.Runs) != 3 {
		t.Fatalf("invalid gap replay: %v %+v", err, r)
	}
	for i, run := range r.Runs {
		if run.Stress != int64(i+1) || run.Dust != 0 ||
			!slices.Equal(run.Hard, []string{"2023-05-09"}) || !slices.Equal(run.Peak, run.Hard) {
			t.Fatalf("gap must trip both breakers once at %dx: %+v", i+1, run)
		}
	}
	return r
}

func checkGapCash723(t *testing.T, run barbell500.Run) {
	t.Helper()
	want := map[string]string{"GLD": "2023-05-10", "BTC/USD": "2023-05-10"}
	if !run.Halted || !reflect.DeepEqual(run.Flattened, want) ||
		run.Sides != [2]int{2, 2} || run.Switches != run.Sides {
		t.Fatalf("expected exactly two complete next-open exits: %+v", run)
	}
	// Compute actual sellable value at both opens. An entry floor must
	// never strand a position above the $10 liquidation minimum.
	gap, cash := money.Int(50), money.Int(50)
	for k, leg := range []struct {
		buy, sell, floor, gapPrice, exitPrice int64
	}{
		{5, 5, 100, 42, 40},
		{15, 25, 150, 63, 62},
	} {
		units := money.Int(225 * 100).Quo(money.Int(10000 + leg.buy*run.Stress))
		entry := units.Mul(money.Int(100))
		gapValue := units.Mul(money.Int(leg.gapPrice))
		gross := units.Mul(money.Int(leg.exitPrice))
		if gapValue.Cmp(money.Int(leg.floor)) >= 0 || gross.Cmp(gapValue) >= 0 || gross.Cmp(money.Int(10)) < 0 {
			t.Fatalf("sleeve %d did not exercise sub-floor liquidation: %s -> %s", k, gapValue, gross)
		}
		sellFee := gross.Mul(money.Int(leg.sell * run.Stress)).Quo(money.Int(10000))
		if run.Fees[k] != money.Int(225).Sub(entry).Add(sellFee) {
			t.Fatalf("%dx incomplete liquidation fees: %v", run.Stress, run.Fees)
		}
		gap = gap.Add(gapValue)
		cash = cash.Add(gross).Sub(sellFee)
	}
	start := money.Int(500)
	if gap.Cmp(money.Int(425)) >= 0 || start.Sub(gap).Quo(start).Cmp(money.MustParse("0.15")) <= 0 ||
		run.Final != cash || run.MaxDD != start.Sub(cash).Quo(start) {
		t.Fatalf("%dx gap %s, expected flat cash %s, got %+v", run.Stress, gap, cash, run)
	}
}

func TestSPYScaleGapCrash723(t *testing.T) {
	first := gapRun723(t, barbell500.EnforceBreaker)
	for _, run := range first.Runs {
		checkGapCash723(t, run)
	}
	// Same opens without enforcement. Both books survive Wednesday,
	// sell into Thursday's recovery, and the later ETH trade is funded.
	control := gapRun723(t, barbell500.Audit)
	for i, run := range control.Runs {
		if run.Halted || len(run.Flattened) != 0 || run.Sides != [2]int{2, 4} ||
			run.Switches != run.Sides || run.Final.Cmp(money.Int(500)) <= 0 || run.Final.Cmp(first.Runs[i].Final) <= 0 {
			t.Fatalf("recovery control did not trade through the gap: %+v", run)
		}
	}
	again := gapRun723(t, barbell500.EnforceBreaker)
	before, err := json.Marshal(first)
	if err != nil {
		t.Fatal(err)
	}
	after, err := json.Marshal(again)
	if err != nil || !bytes.Equal(before, after) || !reflect.DeepEqual(first, again) {
		t.Fatalf("gap replay changed across an intervening audit: %v %s vs %s", err, before, after)
	}
}
