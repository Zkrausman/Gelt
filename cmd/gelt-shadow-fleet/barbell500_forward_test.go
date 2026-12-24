package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gelt/internal/etfshadow"
	"gelt/internal/shadowfleet"
)

func daily734(at time.Time) shadowfleet.CoinbaseFrame {
	f := shadowfleet.CoinbaseFrame{At: at}
	for _, s := range []string{"BTC/USD", "ETH/USD", "SOL/USD", "AVAX/USD", "LINK/USD", "LTC/USD"} {
		f.Bars = append(f.Bars, shadowfleet.CoinbaseBar{
			Bar:       shadowfleet.Bar{Symbol: s, T: at.AddDate(0, 0, -1), O: "100", H: "101", L: "99", C: "100", V: "1"},
			Timeframe: "1d", Closed: true, Provenance: "coinbase-exchange received_at=" + at.Add(time.Minute).Format(time.RFC3339),
		})
	}
	return f
}

func TestBarbellForwardFormats(t *testing.T) {
	e := forwardFixture(t, 2)
	now := e.AsOf.AddDate(0, 0, 1)
	last := now.Truncate(24 * time.Hour)
	a, b := daily734(last.AddDate(0, 0, -1)), daily734(last)
	lines := append(append(forwardJSON(t, a), '\n'), forwardJSON(t, b)...)
	lines = append(lines, '\n')
	raw := forwardJSON(t, e)
	r, err := barbellRecord(raw, lines, false, now)
	if err != nil || r.State != "warmup" || r.Equity.String() != "500.00" || r.AsOf != last ||
		r.CryptoSHA != fmt.Sprintf("%x", sha256.Sum256(lines)) || r.ETFSHA != fmt.Sprintf("%x", sha256.Sum256(raw)) ||
		r.BarsProcessed != 2 || r.Status != "NOT_QUALIFIED" || !r.Tier3Locked || r.Route != "ROUTE_SHADOW_ONLY" {
		t.Fatalf("short ETF + JSONL: %+v %v", r, err)
	}
	frames := forwardJSON(t, []shadowfleet.CoinbaseFrame{a, b})
	for _, bad := range [][]byte{bytes.Replace(frames, []byte("1d"), []byte("1h"), 1), bytes.Replace(frames, []byte("LINK/USD"), []byte("ETH/USD"), 1),
		append(frames, 'x'), bytes.Replace(lines, []byte("\n"), []byte("\n\n"), 1), forwardJSON(t, []shadowfleet.CoinbaseFrame{a, a}), forwardJSON(t, []shadowfleet.CoinbaseFrame{b, a})} {
		if _, err := barbellRecord(raw, bad, true, now); err == nil {
			t.Fatal("accepted malformed daily tape")
		}
	}
	for _, bad := range [][]byte{bytes.Replace(raw, []byte(`"t":`), []byte(`"t":null,"t":`), 1),
		bytes.Replace(raw, []byte(`"o":103`), []byte(`"o":1e2`), 1), bytes.Replace(raw, []byte(`"c":100`), []byte(`"c":0`), 1)} {
		if _, err := barbellRecord(bad, frames, true, now); err == nil {
			t.Fatal("accepted malformed short ETF tape")
		}
	}
	e = forwardFixture(t, 126)
	envelope := etfSnapshot{etfOrigin, "iex", "all", "1Day", e, []etfshadow.Book{}}
	last = e.AsOf.Truncate(24*time.Hour).AddDate(0, 0, 1)
	frames = forwardJSON(t, []shadowfleet.CoinbaseFrame{daily734(last)})
	if r, err := barbellRecord(forwardJSON(t, envelope), frames, true, last.Add(time.Hour)); err != nil || r.Mode != "invvol" || r.State != "warmup" {
		t.Fatalf("envelope: %+v %v", r, err)
	}
}

func TestBarbellForwardPrivateCLI(t *testing.T) {
	dir := collectorScratch(t)
	input := collectorScratch(t)
	e := forwardFixture(t, 2)
	now := e.AsOf.AddDate(0, 0, 1)
	cp := digestFixture(t, input, "daily.jsonl", forwardJSON(t, daily734(now.Truncate(24*time.Hour))))
	ep := digestFixture(t, input, "etf.json", forwardJSON(t, e))
	args := []string{"-op=" + barbellForwardOp, "-etf-tape", ep, "-crypto-tape", cp, "-out", dir}
	var out bytes.Buffer
	reject := func(a []string) {
		t.Helper()
		out.Reset()
		if err := simulateBarbellForward(a, &out, now); err == nil || out.Len() != 0 {
			t.Fatalf("accepted %v", a)
		}
	}
	for _, extra := range [][]string{{"-op", "collect-bars"}, {"-json", "-json"}, {"-invvol=false"}, {"-invvol", "-invvol"}, {"--"}, {"-paper"}, {"-env-file", "unused"}, {"-variant", "spyscale"}, {"-out", dir}} {
		reject(append(args, extra...))
	}
	if err := os.Chmod(dir, 0750); err != nil { // #nosec G302 -- empty synthetic refusal directory
		t.Fatal(err)
	}
	reject(args)
	if err := os.Chmod(dir, 0700); err != nil { // #nosec G302 -- restore owner-only directory
		t.Fatal(err)
	}
	link := filepath.Join(input, "alias")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	reject(append(append([]string{}, args[:len(args)-1]...), link))
	if err := simulateBarbellForward(args, &out, now); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(dir, "barbell.forward.json")
	raw, err := os.ReadFile(filepath.Clean(dst))
	if err != nil || out.String() != fmt.Sprintf("{\"sha256\":\"%x\"}\n", sha256.Sum256(raw)) {
		t.Fatalf("%v %s", err, out.String())
	}
	var r barbellReceipt
	if json.Unmarshal(raw, &r) != nil || r.State != "warmup" {
		t.Fatal(string(raw))
	}
	if err := os.Link(dst, filepath.Join(input, "other")); err != nil {
		t.Fatal(err)
	}
	reject(args)
	if err := os.Remove(dst); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(ep, dst); err != nil {
		t.Fatal(err)
	}
	reject(args)
	if got, err := os.ReadFile(filepath.Clean(ep)); err != nil || !bytes.Equal(got, forwardJSON(t, e)) {
		t.Fatal("changed input")
	}
}
