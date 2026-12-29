package barbellpaper

import (
	"context"
	"slices"
	"testing"
	"time"

	"gelt/internal/barbell500"
	"gelt/internal/money"
)

// Same GLD open, same virtual $225 budget and no price movement. The
// unrounded first mark distinguishes the two accounting contracts.
func TestShadowParityFirstFill(t *testing.T) {
	m, err := parityHistory("rotation", 0)
	if err != nil {
		t.Fatal(err)
	}
	shadow, err := barbell500.SimulateForwardCappedCore(m.etf, m.crypto, true)
	if err != nil || shadow.ETFHeld != "GLD" || shadow.ETFCap != money.Int(225) || shadow.BarsProcessed != 57 {
		t.Fatal(shadow, err)
	}
	f := parityReceipt(m.etf, m.crypto, shadow)
	_, a := funded(t)
	a.At, a.Cash, a.Equity = f.AsOf.Add(13*time.Hour+30*time.Minute), "500.00", "500.00"
	dir := t.TempDir()
	root := journal(t, dir)
	putPublication(t, root, budgetFile, a.Budget)
	p := previewSleeve(t, f, a, Pricing{})
	if len(p.Intents) != 1 || p.Intents[0].Order == nil || p.Intents[0].Target.String() != "225.00" {
		t.Fatal(p)
	}
	o := *p.Intents[0].Order
	simulateSleeve(t, dir, f, a, placement(t, o))
	a.At, a.Cash = a.At.Add(time.Minute), "275.00"
	a.Positions = append(a.Positions, position{"GLD", "2.250000000", "2.250000000", "100.000000000"})
	putPublication(t, root, "post.json", a.snapshot)
	putPublication(t, root, "terminal.json", script{report(t, o, "filled", "2.25", "100", "0")})
	pub, err := PublishFills(t.Context(), root)
	if err != nil || pub.Fills != 1 || pub.VirtualEquity != "500.00" || pub.FeesPaidUSD != "0.00" {
		t.Fatal(pub, err)
	}
	delta := money.MustParse(pub.VirtualEquity).Sub(shadow.Equity)
	if delta != money.Int(225).Quo(money.Int(2001)) {
		t.Fatal(delta)
	}
	t.Logf("GLD target %s shadow %s Paper %s exact difference %s", p.Intents[0].Target, shadow.Equity, pub.VirtualEquity, delta)
}

func TestShadowParitySequences(t *testing.T) {
	raw := []byte(`{"schema":"gelt.synthetic.barbell_paper_parity.v1","tier3_locked":true,"suite":"full","mock_lookup_prefix":"https://paper-api.alpaca.markets/v2/orders:by_client_order_id?client_order_id=","mock_submit":"https://paper-api.alpaca.markets/v2/orders"}`)
	report, err := ShadowParity(t.Context(), raw)
	if err != errParityDrift || report.Verdict != "DRIFT" || !report.Synthetic || !report.Locked || report.Route != barbell500.Route ||
		report.Status != "NOT_QUALIFIED" || report.Floor != "0.000207247" || len(report.Rows) != 28 || len(report.FloorChecks) != 4 {
		t.Fatal(report, err)
	}
	rows := map[string][]parityRow{}
	for _, row := range report.Rows {
		rows[row.Sequence] = append(rows[row.Sequence], row)
		if money.MustParse(row.PaperCash).Cmp(money.Int(50)) < 0 || money.MustParse(row.TotalBTC).Cmp(owner) < 0 || row.TotalBTC != row.AvailableBTC ||
			row.ShadowBreaker != row.PaperBreaker || row.At.Before(row.Bar) {
			t.Fatal(row)
		}
	}
	for _, name := range []string{"cash", "rotation", "crypto", "reserve", "reweight", "breaker", "dust"} {
		if len(rows[name]) != 4 {
			t.Fatal(name)
		}
	}
	for _, row := range rows["cash"] {
		if row.Difference != "0" || len(row.Drift) != 0 || row.Fills != 0 {
			t.Fatal(row)
		}
	}
	rotation := rows["rotation"]
	if rotation[0].Difference != "75/667" || rotation[0].Fills != 1 || rotation[1].ShadowHoldings[0] != "TLT" ||
		rotation[1].PaperHoldings[0] != "GLD" || !slices.Contains(rotation[2].Actions, "TLT@225.00:AWAIT_EXIT") ||
		rotation[2].PaperHoldings[0] != "" || rotation[3].PaperHoldings[0] != "TLT" || rotation[3].ShadowHoldings[0] != "" {
		t.Fatal(rotation)
	}
	crypto := rows["crypto"]
	if crypto[0].TotalBTC != "2.244582247" || crypto[0].PaperFees != "0.5625" || crypto[0].PaperEquity != "499.4375" ||
		crypto[1].TotalBTC != OwnerBTCFloor || crypto[2].PaperHoldings[1] != "ETH/USD" || crypto[2].ShadowHoldings[1] != "ETH/USD" {
		t.Fatal(crypto)
	}
	if first := rows["reserve"][0]; first.PaperCash != "50.00" || first.Fills != 2 {
		t.Fatal(first)
	}
	if cap := rows["reweight"][2]; cap.Crypto != "300" || cap.ETF != "150" || !slices.Contains(cap.Drift, "target:BTC/USD") {
		t.Fatal(cap)
	}
	crash := rows["breaker"]
	// Wednesday's off-hours mark must use Wednesday's GLD session,
	// then flatten at Thursday's first eligible open.
	for _, i := range []int{1, 2} {
		m, err := parityHistory("breaker", i+1)
		if err != nil {
			t.Fatal(err)
		}
		gld := m.etf.Bars["GLD"]
		bar := gld[len(gld)-1]
		if !bar.At.Truncate(24*time.Hour).Equal(crash[i].At.Truncate(24*time.Hour)) || money.Int(275).Add(bar.Open).String() != crash[i].PaperEquity {
			t.Fatalf("Paper at %s marked %s with 275 cash and one GLD at %s", crash[i].At, crash[i].PaperEquity, bar.Open)
		}
	}
	if crash[1].At.Hour() != 21 || crash[2].At.Hour() != 13 || crash[2].At.Minute() != 30 || crash[1].PaperEquity != "425" || !crash[1].ShadowBreaker || crash[1].Fills != 0 || !slices.Contains(crash[1].Actions, "GLD@0.00:NYSE_CLOSED") ||
		!crash[2].PaperBreaker || crash[2].Fills != 1 || crash[2].PaperHoldings[0] != "" || crash[2].ShadowHoldings[0] != "" {
		t.Fatal(crash)
	}
	dust := rows["dust"]
	if dust[1].Fills != 0 || !slices.Contains(dust[1].Actions, "BTC/USD@0.00:CRYPTO_MINIMUM") || dust[1].ShadowHoldings[1] != "BTC/USD" ||
		dust[2].Fills != 1 || dust[2].TotalBTC != OwnerBTCFloor || !dust[2].PaperBreaker {
		t.Fatal(dust)
	}
}

func TestShadowParityFloorAndCancellation(t *testing.T) {
	for _, q := range [][2]string{{OwnerBTCFloor, "0.000207246"}, {"0.000207246", OwnerBTCFloor}, {"0.000207246", "0.000207246"}} {
		s := snapshot{Cash: "500.00", Positions: []position{{"BTC/USD", q[0], q[1], "100.000000000"}}}
		if _, _, err := parityMark(s); err == nil {
			t.Fatal(q)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if r, err := ShadowParity(ctx, []byte(`{"schema":"gelt.synthetic.barbell_paper_parity.v1","tier3_locked":true,"suite":"cash"}`)); err == nil || r.Verdict != "" {
		t.Fatal(r, err)
	}
}
