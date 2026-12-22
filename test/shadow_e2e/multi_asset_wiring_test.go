//go:build linux

package shadow_e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"gelt/internal/shadowfleet"
	"gelt/internal/wiring"
	"gelt/pkg/store"
)

func TestMultiAssetWiring(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	o := options(t)
	o.Manifests = filepath.Join(o.Dir, "rules")
	check(t, os.Mkdir(o.Manifests, 0700))
	symbols := []string{"BTC/USD", "ETH/USD", "SOL/USD", "AVAX/USD", "LTC/USD", "LINK/USD"}
	const packet = `{"version":1,"strategy_id":"book-%02d","fee_bps":25,"slippage_bps":5,"starting_cash":"%d","rules":[{"schema":"crypto-rules/v5","venue":"alpaca","symbol":"%s","timeframe":"1Hour","position":"LONG","cash":"zero","min_hold_hours":0,"cooldown_hours":0,"session_utc_start":0,"session_utc_end":0,"atr_period":0,"atr_trail_mult_bps":0,"signals":[{"kind":"donchian_channel","n":1,"m":1}]}]}`
	const books = 7 // Six assets, with two separately funded BTC books.
	for i := range books {
		raw := fmt.Sprintf(packet, i, 1024<<(i%5), symbols[i%6])
		check(t, os.WriteFile(filepath.Join(o.Manifests, fmt.Sprintf("%d.json", i)), []byte(raw), 0600))
	}
	var bars []shadowfleet.Bar
	start := time.Date(2025, 1, 2, 9, 0, 0, 0, time.UTC)
	for i, price := range []int{100, 101, 100, 100} {
		for j, symbol := range symbols {
			p := strconv.Itoa(price + j)
			bars = append(bars, shadowfleet.Bar{Symbol: symbol, T: start.Add(time.Duration(i) * time.Hour), O: p, H: p, L: p, C: p, V: "1"})
		}
	}
	o.Tape = filepath.Join(o.Dir, "bars.json")
	check(t, os.WriteFile(o.Tape, tapeBytes(t, bars), 0600))
	result, err := wiring.Replay(ctx, o)
	check(t, err)
	require(t, len(result.States) == books, len(result.States))
	root := filepath.Join(o.Dir, "spine")
	db, err := store.OpenFleetStore(filepath.Join(root, "fleet.db"))
	check(t, err)
	defer func() { check(t, db.Close()) }()
	for i, s := range result.States {
		require(t, s.ID == fmt.Sprintf("book-%02d", i) && s.Bars == 4 && s.Last.Equal(start.Add(3*time.Hour)) && s.Legs[0].Symbol == symbols[i%6] && s.Initial.RatString() == strconv.Itoa(1024<<(i%5)), s)
		b, err := db.Book(ctx, s.ID)
		check(t, err)
		require(t, b.Qty.IsZero() && b.Fees.Sign() > 0 && b.Cash.Fixed(6) == s.Equity.FloatString(6), b)
		data, err := os.ReadFile(filepath.Join(root, "fleet", s.ID+".jsonl")) // #nosec G304 -- synthetic replay
		check(t, err)
		require(t, bytes.Count(data, []byte("\n")) == 4 && bytes.Count(data, []byte(`"Side":"buy"`)) == 1 && bytes.Count(data, []byte(`"Side":"sell"`)) == 1, s.ID)
	}
	var rows bytes.Buffer
	check(t, db.ExportJSONL(ctx, &rows))
	require(t, bytes.Count(rows.Bytes(), []byte(`"timeframe":"1h"`)) == 24 && bytes.Count(rows.Bytes(), []byte(`"table":"lifecycle_receipts"`)) == books*4, "hourly bar/receipt count")
	out := httptest.NewRecorder()
	result.Console.ServeHTTP(out, httptest.NewRequestWithContext(ctx, "GET", "/api/state", nil))
	var view struct{ Fleet []struct{ ID string } }
	check(t, json.Unmarshal(out.Body.Bytes(), &view))
	require(t, out.Code == 200 && len(view.Fleet) == books, "Cobalt book count")
	for i, b := range view.Fleet {
		require(t, b.ID == result.States[i].ID, b.ID)
	}
	check(t, ctx.Err())
}
