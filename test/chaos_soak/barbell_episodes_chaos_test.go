//go:build linux

package chaos_soak

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gelt/internal/etfshadow"
	"gelt/internal/money"
	"gelt/internal/shadowfleet"
	"gelt/pkg/server"
)

// A synthetic BTC breakout followed by a dip and recovery every two days
// generates a large real receipt without padding or duplicating wire rows.
func episodeInputs757(t *testing.T) (string, []shadowfleet.CoinbaseFrame) {
	t.Helper()
	end := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	dates, err := etfshadow.Sessions(end)
	check(t, err)
	macro := etfshadow.Tape{AsOf: end, Calendar: etfshadow.Calendar, Tier3Locked: true,
		Route: etfshadow.Route, Bars: map[string][]etfshadow.Bar{}}
	for _, s := range etfshadow.Symbols() {
		for _, at := range dates {
			macro.Bars[s] = append(macro.Bars[s], etfshadow.Bar{At: at, Open: money.Int(100), Close: money.Int(100)})
		}
	}
	path := filepath.Join(private757(t), "macro.json")
	check(t, os.WriteFile(path, encode663(t, macro), 0600))
	frames := make([]shadowfleet.CoinbaseFrame, 600)
	for i := range frames {
		at := end.AddDate(0, 0, i+1-len(frames))
		frames[i].At = at
		for _, symbol := range []string{"BTC/USD", "ETH/USD", "SOL/USD", "AVAX/USD", "LINK/USD", "LTC/USD"} {
			price := "100"
			if symbol == "BTC/USD" {
				switch {
				case i < 100:
					price = fmt.Sprint(100 + i)
				case i >= 593:
					price = "55"
				default:
					price = fmt.Sprint(200 - i%2)
				}
			}
			frames[i].Bars = append(frames[i].Bars, shadowfleet.CoinbaseBar{
				Bar:       shadowfleet.Bar{Symbol: symbol, T: at.AddDate(0, 0, -1), O: price, H: price, L: price, C: price, V: "1"},
				Timeframe: "1d", Closed: true, Provenance: "coinbase-exchange received_at=" + at.Add(time.Minute).Format(time.RFC3339),
			})
		}
	}
	return path, frames
}

type episodeReceipt757 struct {
	State    string            `json:"state"`
	Equity   string            `json:"equity"`
	MaxDD    string            `json:"max_dd_pct"`
	Trips    int               `json:"breaker_trips"`
	Bars     int               `json:"bars_processed"`
	Episodes []json.RawMessage `json:"drawdown_episodes"`
}

func episodeChaos757(t *testing.T, bin string) {
	etf, frames := episodeInputs757(t)
	crypto := filepath.Join(private757(t), "crypto.json")
	const name = "barbell.forward.json"
	output := private757(t)
	for _, key := range []string{"GELT_COBALT_BARBELL_INVVOL", "GELT_COBALT_LEADERBOARD", "GELT_COBALT_BENCH_SUMMARY",
		"GELT_COBALT_ETF_FORWARD", "GELT_COBALT_ETF_LOWVOL", "GELT_COBALT_OPTIONS_DIR"} {
		t.Setenv(key, "")
	}
	t.Setenv("GELT_COBALT_BARBELL_FORWARD", filepath.Join(output, name))
	console := server.NewCobaltConsole(server.CobaltFiles{})
	publish := func(dir string, n int, ok bool) episodeReceipt757 {
		t.Helper()
		check(t, os.WriteFile(crypto, encode663(t, frames[:n]), 0600))
		raw := cli757(t, bin, ok, "-op", "simulate-barbell-forward", "-json", "-etf-tape", etf, "-crypto-tape", crypto, "-out", dir)
		var r episodeReceipt757
		if !ok {
			return r
		}
		saved := fixtureBytes(t, dir, name)
		check(t, json.Unmarshal(saved, &r))
		if !bytes.Equal(raw, append(saved, '\n')) || len(saved) <= 64<<10 || len(saved) > 512<<10 ||
			r.Bars != n || len(r.Episodes) < 200 {
			t.Fatalf("wrong receipt: %d bytes, %d episodes, %d bars", len(saved), len(r.Episodes), r.Bars)
		}
		t.Logf("%d bars, %d episodes, %d bytes, %s", r.Bars, len(r.Episodes), len(saved), r.State)
		return r
	}
	project := func(r episodeReceipt757, breaker string) {
		t.Helper()
		rec := httptest.NewRecorder()
		console.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/state", nil))
		var doc struct {
			Forward struct {
				Locked bool   `json:"tier3_locked"`
				Route  string `json:"route"`
				Fixed  struct {
					episodeReceipt757
					EquityUSD string `json:"equity_usd"`
					Status    string `json:"status"`
					Breaker   string `json:"breaker_state"`
				} `json:"fixed"`
			} `json:"barbell_forward"`
		}
		check(t, json.Unmarshal(rec.Body.Bytes(), &doc))
		f := doc.Forward.Fixed
		if rec.Code != http.StatusOK || !doc.Forward.Locked || doc.Forward.Route != "ROUTE_SHADOW_ONLY" ||
			f.Status != "NOT_QUALIFIED" || f.State != r.State || f.Bars != r.Bars || f.Breaker != breaker ||
			f.EquityUSD == "" || f.EquityUSD != r.Equity || f.MaxDD == "" || f.MaxDD != r.MaxDD ||
			bytes.Contains(rec.Body.Bytes(), []byte("drawdown_episodes")) {
			t.Fatalf("Cobalt projection mismatch: %+v", f)
		}
	}
	before := publish(output, 593, true)
	if before.State != "active" || before.Trips != 0 {
		t.Fatal("missing active control")
	}
	for _, row := range before.Episodes {
		var e struct {
			Recovered bool `json:"recovered"`
		}
		check(t, json.Unmarshal(row, &e))
		if !e.Recovered {
			t.Fatal("prefix ends with an open episode")
		}
	}
	project(before, "ARMED")
	prior := fixtureBytes(t, output, name)
	// Revise one historical dip. The extended tape must be independently
	// publishable, but it must not replace the already recovered history.
	b := &frames[301].Bars[0]
	b.O, b.H, b.L, b.C = "198", "199", "198", "199"
	revised := publish(private757(t), 600, true)
	if revised.Trips != 1 || len(revised.Episodes) <= len(before.Episodes) ||
		bytes.Equal(encode663(t, revised.Episodes[:len(before.Episodes)]), encode663(t, before.Episodes)) {
		t.Fatal("fault did not revise a closed episode across the trip")
	}
	publish(output, 600, false)
	if !bytes.Equal(prior, fixtureBytes(t, output, name)) {
		t.Fatal("rejected update modified history")
	}
	project(before, "ARMED")
	b.O, b.H, b.L, b.C = "199", "199", "199", "199"
	after := publish(output, 600, true)
	if after.State != "breaker_halted" || after.Trips != 1 || len(after.Episodes) != len(before.Episodes)+1 {
		t.Fatal("missing breaker episode")
	}
	for i, row := range before.Episodes {
		if !bytes.Equal(row, after.Episodes[i]) {
			t.Fatalf("changed recovered episode %d", i)
		}
	}
	project(after, "TRIPPED")
}
