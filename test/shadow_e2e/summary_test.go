//go:build linux

package shadow_e2e

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gelt/internal/shadowfleet"
	"gelt/internal/wiring"
	"gelt/pkg/reportdir"
)

type summaryView struct {
	Schema string
	Books  []struct {
		ID     string `json:"strategy_id"`
		Dust   string `json:"dust_usd"`
		Net    string `json:"net_pnl_usd"`
		Ledger struct {
			Asset, Fees, Position, Realized string
			Matches                         []struct{ PnL string }
		} `json:"accounting_before_dust"`
	}
	Plan struct {
		Equity string
		Trades []struct{ Symbol, Side, Quantity string }
	} `json:"hypothetical_drift"`
	OpenMetrics string
}

func TestSpineSummary(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	for range 2 {
		o := options(t)
		result, err := wiring.Replay(ctx, o)
		check(t, err)
		dir := filepath.Join(o.Dir, "spine", "reports")
		entries, err := os.ReadDir(dir)
		check(t, err)
		require(t, len(entries) == 3, entries)
		read := func(name string) []byte {
			t.Helper()
			path := filepath.Join(dir, name)
			info, err := os.Lstat(path)
			check(t, err)
			require(t, info.Mode().IsRegular() && info.Mode().Perm() == 0600, info)
			raw, err := os.ReadFile(path) // #nosec G304 -- private replay artifacts
			check(t, err)
			return raw
		}
		raw, bundle := read("shadow-status.json"), read("report-bundle.json")
		got, err := reportdir.LoadDirectory(dir)
		check(t, err)
		require(t, bytes.Equal(got, bundle) && bytes.Equal(result.Summary, raw), "artifact readback drift")
		for hash, data := range map[string][]byte{
			"6e340e517d4edc0cf55464fec6c436669a47d281f096a4573c89b33c7cd9da04": raw,
			"17077c2218cf05ee8d8892290a72397de6bbf93474a8491471d0bd94ddc7ad61": bundle,
		} {
			require(t, fmt.Sprintf("%x", sha256.Sum256(data)) == hash, "unexpected replay bytes", string(data))
		}
		var view summaryView
		check(t, json.Unmarshal(raw, &view))
		require(t, view.Schema == "gelt.synthetic.spine.v1" && len(view.Books) == 2 && len(view.Plan.Trades) == 2, view)
		btc := view.Books[0]
		require(t, btc.ID == "btc-short-window" && btc.Ledger.Asset == "BTC/USD" &&
			btc.Ledger.Position == "0.958655287000000000" && len(btc.Ledger.Matches) == 0 &&
			btc.Dust == "0.000007707600000000" && btc.Net == "1407.997915300000000000", btc)
		require(t, view.Plan.Equity == "22815.995839406000000000" && view.Plan.Trades[0].Side == "sell" &&
			view.Plan.Trades[0].Quantity == "0.095865528367000000", view.Plan)
		require(t, strings.Contains(view.OpenMetrics, `gelt_book_equity_usd{book="02"} 11407.997924106000000000`) &&
			strings.HasSuffix(view.OpenMetrics, "gelt_tier3_locked 1\n# EOF\n"), view.OpenMetrics)
		lines := bytes.Split(bytes.TrimSpace(read("telemetry.jsonl")), []byte("\n"))
		require(t, len(lines) == len(view.Books), lines)
		for i, line := range lines {
			var event struct {
				Time       time.Time
				Msg, Asset string
				ID         string `json:"strategy_id"`
				Net        string `json:"net_pnl_usd"`
			}
			check(t, json.Unmarshal(line, &event))
			book := view.Books[i]
			require(t, !event.Time.IsZero() && event.Msg == "synthetic replay reconciled" &&
				event.Asset == book.Ledger.Asset && event.ID == book.ID && event.Net == book.Net, event)
		}
	}
	check(t, ctx.Err())
}

func TestSpineRoundTrip(t *testing.T) {
	o := options(t)
	raw, err := os.ReadFile(o.Tape) // #nosec G304 -- committed synthetic bars
	check(t, err)
	var bars []shadowfleet.Bar
	check(t, json.Unmarshal(raw, &bars))
	bars = bars[:16]
	for i := range bars[10:] {
		b := &bars[10+i]
		price := []string{"10150", "101.5"}[i%2]
		b.O, b.H, b.L, b.C = price, price, price, price
	}
	raw, err = json.Marshal(bars)
	check(t, err)
	o.Tape = filepath.Join(o.Dir, "exit.json")
	check(t, os.WriteFile(o.Tape, raw, 0600))
	result, err := wiring.Replay(t.Context(), o)
	check(t, err)
	var view summaryView
	check(t, json.Unmarshal(result.Summary, &view))
	require(t, len(view.Books) == 2 && len(view.Plan.Trades) == 2, view)
	for i, b := range view.Books {
		require(t, b.Ledger.Position == "0.000000000000000000" && len(b.Ledger.Matches) == 1 &&
			b.Ledger.Realized == b.Ledger.Matches[0].PnL && view.Plan.Trades[i].Side == "buy", b)
		require(t, b.Dust == []string{"0.000008207403812500", "0.000000996032201250"}[i] &&
			b.Ledger.Fees == []string{"49.313714968671187500", "49.313714987439298750"}[i] &&
			b.Net == []string{"-298.827728000000000000", "-298.827721000000000000"}[i], b)
	}
	require(t, strings.Contains(view.OpenMetrics, `gelt_book_drawdown_bps{book="01"} 298.827728`), view.OpenMetrics)
}
