package proptest

import (
	"bytes"
	"encoding/json"
	"reflect"
	"slices"
	"strconv"
	"testing"
	"time"

	"gelt/internal/barbell500"
	"gelt/internal/money"
)

type replay723 func(barbell500.Tape, barbell500.Tape, barbell500.Mode) (barbell500.Result, error)

func run723(t *testing.T, replay replay723, etf, crypto barbell500.Tape, mode barbell500.Mode) barbell500.Result {
	t.Helper()
	result, err := replay(etf, crypto, mode)
	if err != nil || !result.Tier3Locked || result.Route != "ROUTE_SHADOW_ONLY" ||
		result.Source != "synthetic" || result.MinHoldSessions != 1 || len(result.Runs) != 3 {
		t.Fatalf("incomplete shadow replay: %v %+v", err, result)
	}
	for j, run := range result.Runs {
		if run.Stress != int64(j+1) || run.Dust != 0 || !run.Final.Valid() || !run.MaxDD.Valid() {
			t.Fatalf("invalid tier %d: %+v", j+1, run)
		}
	}
	return result
}

func row723(t *testing.T, tape barbell500.Tape, symbol, day string) []string {
	t.Helper()
	at, err := time.Parse(time.DateOnly, day)
	if err != nil {
		t.Fatal(err)
	}
	i, ok := slices.BinarySearch(tape.Sessions, at.Unix())
	if !ok {
		t.Fatalf("missing %s open on %s", symbol, day)
	}
	return tape.Bars[symbol][i]
}

// Both entry signals are observable on May 8. Mark at 75 the next day,
// then liquidate at 160 on May 10. Remove the unrelated August round trip.
// One prior isolated SPY spike produces 21 positive variances among the
// last 252. The smaller May shock beats p90 but not p99. With no history
// of spikes it beats both, and the quarter budget misses the $100 floor.
func shockTapes723(t *testing.T, scale int64, history bool) (barbell500.Tape, barbell500.Tape) {
	t.Helper()
	e, c := metamorphicTapes(scale)
	price := func(n int64) string { return strconv.FormatInt(n*scale, 10) }
	for _, day := range []string{"2023-08-01", "2023-08-02"} {
		row723(t, c, "ETH/USD", day)[1] = price(100)
	}
	row723(t, e, "GLD", "2023-05-09")[0] = price(75)
	row723(t, c, "BTC/USD", "2023-05-09")[0] = price(75)
	if history {
		row723(t, e, "SPY", "2023-02-01")[1] = price(125)
	}
	for _, day := range []string{"2023-05-05", "2023-05-08"} {
		row723(t, e, "SPY", day)[1] = price(105)
	}
	return e, c
}

// No replay accounting helpers. Solve for the two gross notionals and
// keep the unspent ETF budget separate from the untouchable $50 reserve.
func reconcile723(t *testing.T, result barbell500.Result, etfBudget money.Decimal) {
	t.Helper()
	for j, r := range result.Runs {
		sides := [2]int{2, 2}
		if etfBudget.IsZero() {
			sides[0] = 0
		}
		if r.Sides != sides || r.Switches != sides {
			t.Fatalf("targets changed at %dx: %+v", r.Stress, r)
		}
		start := money.Int(500)
		trough, flat, grossGain, fees := money.Int(50), money.Int(50), money.Int(0), money.Int(0)
		for k, budget := range []money.Decimal{etfBudget, money.Int(225)} {
			buy, sell := [2]int64{5, 15}[k]*r.Stress, [2]int64{5, 25}[k]*r.Stress
			entry := budget.Mul(money.Int(10000)).Quo(money.Int(10000 + buy))
			buyFee := entry.Mul(money.Int(buy)).Quo(money.Int(10000))
			exit := entry.Mul(money.Int(8)).Quo(money.Int(5))
			sellFee := exit.Mul(money.Int(sell)).Quo(money.Int(10000))
			cash := money.Int(225).Sub(entry).Sub(buyFee)
			if cash != money.Int(225).Sub(budget) || cash.Sign() < 0 ||
				!r.Fees[k].Valid() || r.Fees[k] != buyFee.Add(sellFee) {
				t.Fatalf("%dx sleeve %d: budget %s, cash %s, fees %s", r.Stress, k, budget, cash, r.Fees[k])
			}
			trough = trough.Add(cash).Add(entry.Mul(money.Int(3)).Quo(money.Int(4)))
			flat = flat.Add(cash).Add(exit).Sub(sellFee)
			grossGain = grossGain.Add(exit.Sub(entry))
			fees = fees.Add(r.Fees[k])
		}
		if r.Final != flat || r.Final.Add(fees) != start.Add(grossGain) ||
			r.MaxDD != start.Sub(trough).Quo(start) {
			t.Fatalf("expected flat cash %s and trough %s, got %+v", flat, trough, r)
		}
		var breaches []string
		var exits map[string]string
		if !etfBudget.IsZero() {
			exits = map[string]string{"GLD": "2023-05-10", "BTC/USD": "2023-05-10"}
			breaches = []string{"2023-05-09"}
		}
		if r.Halted != (exits != nil) || !reflect.DeepEqual(r.Flattened, exits) ||
			!slices.Equal(r.Hard, breaches) || !slices.Equal(r.Peak, breaches) {
			t.Fatalf("%dx wrong breach dates: %+v", r.Stress, r)
		}
		if j > 0 && result.Runs[j-1].Final.Cmp(r.Final) <= 0 {
			t.Fatalf("identical funded targets must lose equity to higher fees at %dx", r.Stress)
		}
	}
}

func mutateFuture723(t *testing.T, e, c barbell500.Tape) {
	t.Helper()
	// Change the first open and close after T. Only Audit
	// can fund the new Friday entries at 160. ETH then
	// sells at 20 on Saturday, QQQ at 20 on Monday.
	row723(t, e, "GLD", "2023-05-11")[0] = "11"
	row723(t, c, "BTC/USD", "2023-05-11")[0] = "12"
	row723(t, e, "QQQ", "2023-05-11")[1] = "110"
	row723(t, c, "ETH/USD", "2023-05-11")[1] = "108"
	row723(t, c, "ETH/USD", "2023-05-12")[1] = "99"
	row723(t, c, "ETH/USD", "2023-05-13")[0] = "20"
	row723(t, e, "QQQ", "2023-05-15")[0] = "20"
}

// Only a complete calendar is valid. Bind all observables through T by
// arranging for the last permitted sales to occur at T. An audit control
// must trade the altered suffix and report two new, distinct breach dates.
func TestLowVolMetamorphic723(t *testing.T) {
	for _, tc := range []struct {
		name   string
		replay replay723
		budget string
	}{
		{"unscaled", barbell500.ReplayWithLowVol, "225"},
		{"p90", barbell500.ReplayWithSPYScale, "112.5"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			run := func(scale int64, mutate bool, mode barbell500.Mode) barbell500.Result {
				e, c := shockTapes723(t, scale, true)
				if mutate {
					mutateFuture723(t, e, c)
				}
				return run723(t, tc.replay, e, c, mode)
			}
			base := run(1, false, barbell500.EnforceBreaker)
			reconcile723(t, base, money.MustParse(tc.budget))
			scaled := run(37, false, barbell500.EnforceBreaker)
			if !reflect.DeepEqual(base, scaled) {
				t.Fatalf("scale changed holdings, fees or exits: %+v vs %+v", base, scaled)
			}
			changed := run(1, true, barbell500.EnforceBreaker)
			raw, err := json.Marshal(base)
			if err != nil {
				t.Fatal(err)
			}
			got, err := json.Marshal(changed)
			if err != nil || !bytes.Equal(raw, got) || !reflect.DeepEqual(base, changed) {
				t.Fatalf("future bars changed locked receipt through May 10: %v %s vs %s", err, raw, got)
			}

			control := run(1, true, barbell500.Audit)
			for j, r := range control.Runs {
				// After recovery, one loss breaches the peak threshold,
				// then both losses together breach the $425 floor.
				if r.Final.Cmp(base.Runs[j].Final) >= 0 || r.Sides != [2]int{4, 4} ||
					r.Halted || len(r.Flattened) != 0 ||
					!slices.Equal(r.Peak, []string{"2023-05-09", "2023-05-13"}) ||
					!slices.Equal(r.Hard, []string{"2023-05-09", "2023-05-15"}) {
					t.Fatalf("expected unchanged prefix and traded suffix in audit: %+v", r)
				}
			}
		})
	}
}

func TestSPYQuarterBelowFloor723(t *testing.T) {
	e, c := shockTapes723(t, 1, false)
	result := run723(t, barbell500.ReplayWithSPYScale, e, c, barbell500.EnforceBreaker)
	reconcile723(t, result, money.Int(0))
}

// At the May 8 open only Friday's SPY shock is known. Making Monday's
// close flat relative to Thursday catches substituting the current close
// for Friday's in the last return. The paired control removes Friday's
// shock too, which really must change the funded size at the same open.
func TestSPYScaleCompletedClose723(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		friday, budget string
	}{
		{"105", "112.5"},
		{"100", "225"},
	} {
		e, c := shockTapes723(t, 1, true)
		row723(t, e, "SPY", "2023-05-08")[1] = "100"
		row723(t, e, "SPY", "2023-05-05")[1] = tc.friday
		result := run723(t, barbell500.ReplayWithSPYScale, e, c, barbell500.EnforceBreaker)
		reconcile723(t, result, money.MustParse(tc.budget))
	}
}
