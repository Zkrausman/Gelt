package proptest

import (
	"bytes"
	"encoding/json"
	"math/big"
	"slices"
	"strconv"
	"testing"
	"time"

	"gelt/internal/barbell500"
	"gelt/internal/money"
)

// The weekly and daily selectors agree on Monday. A quiet crypto
// breakout lines up with that open. Both positions lose 20% on Tuesday,
// double at the next open, and see a fresh tradable signal in August.
// No random walk or dependence on a vendor calendar.
func metamorphicTapes(scale int64) (barbell500.Tape, barbell500.Tape) {
	makeTape := func(first time.Time, weekdays bool, symbols ...string) barbell500.Tape {
		p := barbell500.Tape{
			Tier3Locked: true, Route: "ROUTE_SHADOW_ONLY", Source: "synthetic",
			Bars: make(map[string][][]string),
		}
		end := time.Date(2025, 9, 10, 0, 0, 0, 0, time.UTC)
		for day := first; !day.After(end); day = day.AddDate(0, 0, 1) {
			if weekdays && (day.Weekday() == time.Saturday || day.Weekday() == time.Sunday) {
				continue
			}
			p.Sessions = append(p.Sessions, day.Unix())
			for _, symbol := range symbols {
				open, closePrice := int64(100), int64(100)
				switch day.Format(time.DateOnly) {
				case "2023-05-05":
					if symbol == "GLD" {
						closePrice = 105
					}
				case "2023-05-07":
					if symbol == "BTC/USD" {
						closePrice = 105
					}
				case "2023-05-08":
					if symbol == "GLD" || symbol == "BTC/USD" {
						closePrice = 105
					}
				case "2023-05-09":
					if symbol == "GLD" || symbol == "BTC/USD" {
						open = 80
					}
					if symbol == "BTC/USD" {
						closePrice = 99
					}
				case "2023-05-10", "2023-05-11", "2023-05-12", "2023-05-15":
					open = 160
				case "2023-08-01":
					if symbol == "ETH/USD" {
						closePrice = 105
					}
				case "2023-08-02":
					if symbol == "ETH/USD" {
						closePrice = 99
					}
				}
				p.Bars[symbol] = append(p.Bars[symbol], []string{
					strconv.FormatInt(open*scale, 10), strconv.FormatInt(closePrice*scale, 10),
				})
			}
		}
		return p
	}
	return makeTape(time.Date(2021, 1, 4, 0, 0, 0, 0, time.UTC), true, "GLD", "QQQ", "SMH", "SPY", "TLT", "XLE"),
		makeTape(time.Date(2023, 3, 5, 0, 0, 0, 0, time.UTC), false, "BTC/USD", "ETH/USD")
}

// Independently reconcile the snapshot at the drawdown and the flat
// account. Replay publishes aggregate marks, fees and sides, not individual
// positions. Use rational identities rather than a rounded NAV tolerance.
func checkBarbellBooks(t *testing.T, r barbell500.Run, scale int64, enforce bool) {
	t.Helper()
	equal := func(field string, actual money.Decimal, want *big.Rat) {
		t.Helper()
		got, ok := new(big.Rat).SetString(actual.String())
		if !ok || !actual.Valid() || actual.Sign() < 0 || got.Cmp(want) != 0 {
			t.Fatalf("%dx %s = %s, want %s", r.Stress, field, actual, want)
		}
	}

	// Each entry consumes $225 including its fee. Buying at 100*k
	// multiplies the denominator by k, leaving every USD mark unchanged.
	trough, final := big.NewRat(50, 1), big.NewRat(50, 1)
	for i, rates := range [][2]int64{{5, 5}, {15, 25}} {
		buy, sell := rates[0]*r.Stress, rates[1]*r.Stress
		units := big.NewRat(225*10000, (10000+buy)*100*scale)
		mark := func(price int64) *big.Rat {
			return new(big.Rat).Mul(units, big.NewRat(price*scale, 1))
		}
		entryFee := new(big.Rat).Mul(mark(100), big.NewRat(buy, 10000))
		cash := new(big.Rat).Sub(big.NewRat(225, 1), entryFee)
		cash.Sub(cash, mark(100))
		if cash.Sign() != 0 || units.Sign() <= 0 {
			t.Fatal("invalid all-in position")
		}
		trough.Add(trough, new(big.Rat).Add(cash, mark(80)))
		exitFee := new(big.Rat).Mul(mark(160), big.NewRat(sell, 10000))
		cash.Add(cash, mark(160)).Sub(cash, exitFee)
		fees := new(big.Rat).Add(entryFee, exitFee)
		if i == 1 && !enforce {
			// The August ETH round trip in Audit trades at a flat
			// price with a fresh $225 cap. Only the two fees are lost.
			if cash.Cmp(big.NewRat(225, 1)) < 0 {
				t.Fatal("re-entry cap not funded")
			}
			cost := big.NewRat(225*(buy+sell), 10000+buy)
			cash.Sub(cash, cost)
			fees.Add(fees, cost)
		}
		if cash.Sign() < 0 {
			t.Fatal("negative liquidation cash")
		}
		equal([]string{"ETF fees", "crypto fees"}[i], r.Fees[i], fees)
		final.Add(final, cash)
	}
	drawdown := new(big.Rat).Sub(big.NewRat(500, 1), trough)
	equal("maximum drawdown", r.MaxDD, drawdown.Quo(drawdown, big.NewRat(500, 1)))
	equal("flat cash", r.Final, final)
}

func checkBarbellResult(t *testing.T, result barbell500.Result, scale int64, enforce bool) []byte {
	t.Helper()
	if !result.Tier3Locked || result.Route != "ROUTE_SHADOW_ONLY" || result.Source != "synthetic" ||
		result.MinHoldSessions != 1 || len(result.Runs) != 3 {
		t.Fatal("wrong shadow account or missing fee tiers")
	}
	wantSides := [2]int{2, 4}
	if enforce {
		wantSides[1] = 2
	}
	for i, r := range result.Runs {
		if r.Stress != int64(i+1) || r.Dust != 0 || r.Sides != wantSides || r.Switches != wantSides ||
			r.Halted != enforce || !slices.Equal(r.Hard, []string{"2023-05-09"}) || !slices.Equal(r.Peak, r.Hard) {
			t.Fatalf("scale %d, enforce %t, unexpected account history: %+v", scale, enforce, r)
		}
		if enforce {
			if len(r.Flattened) != 2 || r.Flattened["BTC/USD"] != "2023-05-10" || r.Flattened["GLD"] != "2023-05-10" {
				t.Fatalf("missing next-open liquidation at %dx: %v", r.Stress, r.Flattened)
			}
		} else if len(r.Flattened) != 0 {
			t.Fatal("audit liquidated on the breaker")
		}
		if i > 0 && result.Runs[i-1].Final.Cmp(r.Final) < 0 {
			t.Fatalf("higher fees increased equity at %dx: %s -> %s", r.Stress, result.Runs[i-1].Final, r.Final)
		}
		checkBarbellBooks(t, r, scale, enforce)
	}
	raw, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestBarbellMetamorphic(t *testing.T) {
	type replay func(barbell500.Tape, barbell500.Tape, barbell500.Mode) (barbell500.Result, error)
	defaultReplay := func(left, right barbell500.Tape, mode barbell500.Mode) (barbell500.Result, error) {
		if mode == barbell500.Audit {
			return barbell500.Replay(left, right)
		}
		return barbell500.ReplayWithMode(left, right, mode)
	}
	for _, tc := range []struct {
		name string
		run  replay
	}{
		{"default", defaultReplay},
		{"volcap", barbell500.ReplayWithVolCap},
		{"macro6_lowvol_60", barbell500.ReplayWithLowVol},
	} {
		t.Run(tc.name, func(t *testing.T) {
			run := func(scale int64, mode barbell500.Mode) []byte {
				t.Helper()
				left, right := metamorphicTapes(scale)
				result, err := tc.run(left, right, mode)
				if err != nil {
					t.Fatal(err)
				}
				return checkBarbellResult(t, result, scale, mode == barbell500.EnforceBreaker)
			}
			// Audit proves the post-recovery signal was actually tradable.
			run(1, barbell500.Audit)
			first := run(1, barbell500.EnforceBreaker)
			if !bytes.Equal(first, run(1, barbell500.EnforceBreaker)) {
				t.Fatal("identical tape changed replay bytes")
			}
			if !bytes.Equal(first, run(7, barbell500.EnforceBreaker)) {
				t.Fatal("scaling all prices changed the dollar account or breaker")
			}
		})
	}
}
