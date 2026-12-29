package observer

import (
	"bytes"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"gelt/internal/etfshadow"
	"gelt/internal/money"
	"gelt/internal/shadowfleet"
)

func parityBytes(t *testing.T, v any) []byte {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func syntheticParity(t *testing.T, n int) ([]byte, map[string][]byte) {
	t.Helper()
	first := time.Date(2025, 7, 12, 0, 0, 0, 0, time.UTC).AddDate(0, 0, -89)
	at := first.AddDate(0, 0, n-1)
	dates, err := etfshadow.Sessions(at)
	if err != nil {
		t.Fatal(err)
	}
	e := etfshadow.Tape{Calendar: etfshadow.Calendar, AsOf: at, Route: etfshadow.Route, Tier3Locked: true, Bars: map[string][]etfshadow.Bar{}}
	for _, s := range etfshadow.Symbols() {
		for i, d := range dates {
			closePrice := money.Int(100)
			if s == "GLD" {
				closePrice = money.Int(int64(100 + i))
			}
			e.Bars[s] = append(e.Bars[s], etfshadow.Bar{At: d, Open: money.Int(100), Close: closePrice})
		}
	}
	var frames []shadowfleet.CoinbaseFrame
	for i := range n {
		f := shadowfleet.CoinbaseFrame{At: first.AddDate(0, 0, i)}
		for _, s := range []string{"BTC/USD", "ETH/USD", "SOL/USD", "AVAX/USD", "LINK/USD", "LTC/USD"} {
			b := shadowfleet.Bar{Symbol: s, T: f.At.AddDate(0, 0, -1), O: "100", H: "200", L: "60", C: "100", V: "1"}
			if s == "BTC/USD" {
				b.C = fmt.Sprint(100 + i)
				if i == 90 {
					b.O = "60"
				}
			}
			f.Bars = append(f.Bars, shadowfleet.CoinbaseBar{Bar: b, Timeframe: "1d", Closed: true, Provenance: "coinbase-exchange received_at=" + f.At.Add(time.Minute).Format(time.RFC3339)})
		}
		frames = append(frames, f)
	}
	files := map[string][]byte{"etf.json": parityBytes(t, e), "crypto.json": parityBytes(t, frames)}
	p, err := parityTapes(files["etf.json"], files["crypto.json"], first, at)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range parityBooks {
		files[b.name], err = b.receipt(p)
		if err != nil {
			t.Fatal(err)
		}
	}
	manifest := fmt.Sprintf(`{"schema":"gelt.synthetic.shadow-parity.v1","first_as_of":"%s","last_as_of":"%s","owner_btc_floor":"0.000207247","tier3_locked":true,"route":"ROUTE_SHADOW_ONLY"}`, first.Format(time.DateOnly), at.Format(time.DateOnly))
	return []byte(manifest), files
}

func parityReader(files map[string][]byte) ShadowCheckpoint {
	return func(_, name string) ([]byte, error) {
		if files[name] == nil {
			return nil, errParity
		}
		return files[name], nil
	}
}

func TestShadowParityActiveAndHalt(t *testing.T) {
	for _, n := range []int{90, 91} {
		manifest, files := syntheticParity(t, n)
		r, err := AuditShadowParity(manifest, true, parityReader(files))
		if err != nil || r.ReplayBars != n || r.Checkpoints != 1 || r.Receipts != 4 || r.Drift != "0.000000" || r.Verdict != "TERMINAL_MATCH" {
			t.Fatal(r, err)
		}
		for _, book := range parityBooks[:2] {
			var row parityReceipt
			if json.Unmarshal(files[book.name], &row) != nil || row.ETFHeld != "GLD" || row.CryptoHeld != "BTC/USD" ||
				row.Trips != n-90 || len(row.Episodes) == 0 {
				t.Fatal(row)
			}
			if n == 90 {
				fee := money.MustParse("1.0015")
				if book.mode == "invvol" {
					fee = money.MustParse("1.0025")
				}
				want := money.Int(50).Add(money.Int(225).Quo(money.MustParse("1.0005"))).Add(money.Int(225).Quo(fee))
				if row.Equity != want.Fixed(2) || row.State != "active" {
					t.Fatal(row)
				}
			} else if row.State != "breaker_halted" {
				t.Fatal(row)
			}
		}
	}
}

func TestShadowParityRefusals(t *testing.T) {
	manifest, files := syntheticParity(t, 90)
	const fixed = "barbell.forward.json"
	for _, tc := range []struct{ name, old, new, reason string }{
		{fixed, `"etf_held":"GLD"`, `"etf_held":"TLT"`, "holding_drift"},
		{fixed, `"breaker_trips":0`, `"breaker_trips":1`, "breaker_or_state_drift"},
		{fixed, `"bars_processed":90`, `"bars_processed":89`, "bar_mismatch"},
		{fixed, "ROUTE_SHADOW_ONLY", "OTHER", "lock_or_route"},
		{fixed, "true", "false", "lock_or_route"},
		{fixed, `"mode":"fixed"`, `"mode":"invvol"`, "receipt_mismatch"},
		{fixed, `"equity":`, `"equity":"500.00","equity":`, "receipt_mismatch"},
		{fixed, `"crypto_tape_sha256":"`, `"crypto_tape_sha256":"0`, "hash_mismatch"},
		{"etf.json", "true", "false", "invalid_tape"},
		{"etf.json", "ROUTE_SHADOW_ONLY", "OTHER", "invalid_tape"},
		{"etf.json", `"c":100`, `"c":101`, "hash_mismatch"},
		{"crypto.json", "LINK/USD", "BTC/USD", "invalid_tape"},
		{"crypto.json", `"H":"200"`, `"H":"99"`, "invalid_tape"},
		{"crypto.json", `"V":"1"`, `"V":"1.00"`, "invalid_tape"},
		{"crypto.json", "T00:01:00Z", "T00:00:59Z", "invalid_tape"},
		{"crypto.json", `"Closed":true`, `"Closed":false`, "invalid_tape"},
		{"crypto.json", `"V":"1"`, `"V":"2"`, "hash_mismatch"},
	} {
		old := files[tc.name]
		files[tc.name] = bytes.Replace(old, []byte(tc.old), []byte(tc.new), 1)
		r, err := AuditShadowParity(manifest, true, parityReader(files))
		if err == nil || r.Verdict != "FAIL" || r.Drift != "" || r.Reason != tc.reason {
			t.Fatal(tc, r, err)
		}
		files[tc.name] = old
	}
	for _, bad := range [][]byte{
		bytes.Replace(manifest, []byte("0.000207247"), []byte("0.000207246"), 1),
		bytes.Replace(manifest, []byte("2025-07-12"), []byte("2025-09-11"), 1),
		bytes.Replace(manifest, []byte("true"), []byte("false"), 1),
		bytes.Replace(manifest, []byte("ROUTE_SHADOW_ONLY"), []byte("unknown"), 1),
		append(manifest, '{'),
	} {
		if _, err := AuditShadowParity(bad, false, func(string, string) ([]byte, error) { t.Fatal("read after invalid manifest"); return nil, nil }); err == nil {
			t.Fatal("manifest accepted")
		}
	}
}

func TestShadowParityProgression(t *testing.T) {
	manifest, files := syntheticParity(t, 90)
	var frames []shadowfleet.CoinbaseFrame
	if json.Unmarshal(files["crypto.json"], &frames) != nil {
		t.Fatal("fixture")
	}
	original := frames[20]
	for _, replacement := range []shadowfleet.CoinbaseFrame{frames[19], frames[21], frames[10]} {
		frames[20] = replacement
		files["crypto.json"] = parityBytes(t, frames)
		r, err := AuditShadowParity(manifest, true, parityReader(files))
		if err == nil || r.Reason != "invalid_tape" {
			t.Fatal(r, err)
		}
	}
	frames[20] = original
	files["crypto.json"] = parityBytes(t, frames[:89])
	if _, err := AuditShadowParity(manifest, true, parityReader(files)); err == nil {
		t.Fatal("missing bar")
	}
	files["crypto.json"] = parityBytes(t, frames)
	first := frames[0].At
	old, err := parityTapes(files["etf.json"], files["crypto.json"], first, frames[89].At)
	if err != nil {
		t.Fatal(err)
	}
	_, later := syntheticParity(t, 91)
	next, err := parityTapes(later["etf.json"], later["crypto.json"], first, frames[89].At.AddDate(0, 0, 1))
	if err != nil || !next.extends(old) {
		t.Fatal("extension", err)
	}
	next.frames[0].Bars[0].V = "2"
	if next.extends(old) {
		t.Fatal("revised crypto")
	}
	next.frames[0].Bars[0].V = "1"
	next.etf.Bars["GLD"][0].Open = money.Int(101)
	if next.extends(old) {
		t.Fatal("revised ETF")
	}
}

func TestShadowParityCalendarAndEnvelope(t *testing.T) {
	_, files := syntheticParity(t, 90)
	end := time.Date(2025, 7, 12, 0, 0, 0, 0, time.UTC)
	wrapped := fmt.Appendf(nil, `{"source":"https://data.alpaca.markets/v2/stocks/bars","feed":"iex","adjustment":"all","timeframe":"1Day","tape":%s,"books":[]}`, files["etf.json"])
	if _, err := parityETF(wrapped, end); err != nil {
		t.Fatal(err)
	}
	if _, err := parityETF(wrapped, end.AddDate(0, 0, 3)); err == nil {
		t.Fatal("missing Monday")
	}
	if _, err := parityETF(wrapped, end.AddDate(0, 0, -1)); err == nil {
		t.Fatal("future close")
	}
	var tape etfshadow.Tape
	if json.Unmarshal(files["etf.json"], &tape) != nil {
		t.Fatal("fixture")
	}
	tape.Bars["SPY"][1].At = tape.Bars["SPY"][0].At
	if _, err := parityETF(parityBytes(t, tape), end); err == nil {
		t.Fatal("duplicate session")
	}
}
