//go:build linux

package chaos_soak

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"reflect"
	"testing"
	"time"

	"gelt/internal/money"
	"gelt/internal/options"
)

type portfolioQuote struct {
	Symbol    string `json:"symbol"`
	Bid       string `json:"bid"`
	Ask       string `json:"ask"`
	Timestamp string `json:"timestamp"`
}

// Hash after injection so corrupt prices and missing legs exercise the
// market-data checks independently of the digest mismatch case.
func portfolioCapture(t *testing.T, day int, lastAsk, fault string) options.Snapshot {
	t.Helper()
	at := time.Date(2025, 2, day, 19, 45, 0, 0, time.UTC)
	stamp := at.Format(time.RFC3339Nano)
	var quotes []portfolioQuote
	for _, root := range []string{"IBIT", "QQQ", "SPY"} {
		ask := "1.8"
		if root == "SPY" {
			ask = lastAsk
		}
		long := portfolioQuote{root + "250221C00100000", "1.5", ask, stamp}
		short := portfolioQuote{root + "250221C00105000", "1", "1.1", stamp}
		if root == "QQQ" {
			switch fault {
			case "zero bid":
				long.Bid = "0"
			case "missing short":
				quotes = append(quotes, long)
				continue
			case "replacement":
				short.Symbol = "QQQ250221C00110000"
			case "stale":
				short.Timestamp = at.Add(-15*time.Minute - time.Nanosecond).Format(time.RFC3339Nano)
			case "future":
				long.Timestamp = at.Add(time.Nanosecond).Format(time.RFC3339Nano)
			case "inverted order":
				quotes = append(quotes, short, long)
				continue
			}
		}
		quotes = append(quotes, long, short)
	}
	raw, err := json.Marshal(struct {
		Date   string           `json:"utc_date"`
		Feed   string           `json:"feed"`
		Quotes []portfolioQuote `json:"quotes"`
	}{at.Format(time.DateOnly), "indicative", quotes})
	if err != nil {
		t.Fatal(err)
	}
	s := options.Snapshot{Name: fmt.Sprintf("%x.json", sha256.Sum256(raw)), At: at, Data: raw}
	if fault == "corrupt" {
		s.Data[0] = '!'
	}
	return s
}

func replayThreeRoots(records []options.Snapshot) (options.PortfolioReplay, error) {
	spots := map[string]money.Decimal{"QQQ": money.Int(101), "IBIT": money.Int(101), "SPY": money.Int(101)}
	return options.ReplayPortfolio(records, spots, []string{"SPY", "QQQ", "IBIT"}, money.Int(5000), money.MustParse("0.65"), 2)
}

func TestPortfolioBudgetChaos(t *testing.T) {
	// 82.60 + 82.60 + 84.80 = 250.00 including twelve fees.
	for _, tc := range []struct {
		ask                       string
		count                     int
		committed, reserve, final string
	}{
		{"1.822", 3, "250", "3.90", "4870"},
		{"1.8220000000000001", 2, "165.2", "2.60", "4914.8"},
	} {
		records := []options.Snapshot{portfolioCapture(t, 7, tc.ask, ""), portfolioCapture(t, 10, tc.ask, "")}
		got, err := replayThreeRoots(records)
		if err != nil || !got.Tier3Locked || got.OptionsLiveUnlockUSD != "2500.00" || got.Route != "ROUTE_SHADOW_ONLY" ||
			got.InitialCash != money.Int(5000) || got.RiskCap != money.Int(250) || got.Committed != money.MustParse(tc.committed) ||
			len(got.Marks) != 2 || len(got.Marks[0].Positions) != tc.count || len(got.SkippedRoots) != 3-tc.count {
			t.Fatal(got, err)
		}
		first, last := got.Marks[0], got.Marks[1]
		if first.OpenRisk != got.Committed || first.ExitReserve != money.MustParse(tc.reserve) ||
			first.Cash.Sub(first.ExitReserve) != money.Int(5000).Sub(got.Committed) ||
			!last.OpenRisk.IsZero() || last.Equity != money.MustParse(tc.final) || last.Cash != last.Equity {
			t.Fatal(first, last)
		}
		if tc.count == 2 && got.SkippedRoots[0] != "SPY" {
			t.Fatal(got.SkippedRoots)
		}
	}
}

func TestPortfolioRejectsFaultsAtomically(t *testing.T) {
	capture := func(day int) options.Snapshot { return portfolioCapture(t, day, "1.822", "") }
	a, b, c := capture(6), capture(7), capture(10)
	if got, err := replayThreeRoots([]options.Snapshot{a, b, c}); err != nil || len(got.Marks) != 3 || len(got.Marks[1].Positions) != 3 {
		t.Fatal("bad control", got, err)
	}
	cases := map[string][]options.Snapshot{
		"missing Friday":      {a, c},
		"weekend observation": {b, capture(8), c},
		"reversed dates":      {a, c, b},
		"duplicate":           {a, b, b, c},
	}
	for _, fault := range []string{"zero bid", "missing short", "replacement", "stale", "future", "corrupt", "inverted order"} {
		cases[fault] = []options.Snapshot{a, b, portfolioCapture(t, 10, "1.822", fault)}
	}
	for name, records := range cases {
		t.Run(name, func(t *testing.T) {
			got, err := replayThreeRoots(records)
			if err == nil || !reflect.DeepEqual(got, options.PortfolioReplay{}) {
				t.Fatalf("fault returned a fill or partial receipt: %+v %v", got, err)
			}
		})
	}
}
