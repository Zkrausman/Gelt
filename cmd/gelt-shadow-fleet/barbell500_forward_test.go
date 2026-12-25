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

// End the first 90 daily buckets after the July 2 close. Day 91 adds
// a real exchange session and day 92 is an exchange holiday.
func historyInputs736(t *testing.T) (etfshadow.Tape, []shadowfleet.CoinbaseFrame, time.Time) {
	t.Helper()
	end := time.Date(2025, 7, 3, 0, 0, 0, 0, time.UTC)
	etf := forwardFixture(t, 125)
	if etf.Bars["SPY"][123].At.Truncate(24*time.Hour) != end.AddDate(0, 0, -1) ||
		etf.Bars["SPY"][124].At.Truncate(24*time.Hour) != end {
		t.Fatal("expected July 2 and 3 sessions")
	}
	var frames []shadowfleet.CoinbaseFrame
	for i := range 92 {
		frame := daily734(end.AddDate(0, 0, i-89))
		p := fmt.Sprint(100 + i)
		b := &frame.Bars[0]
		b.O, b.H, b.L, b.C = p, p, p, p
		frames = append(frames, frame)
	}
	return etf, frames, frames[91].At.Add(time.Hour)
}

func historyETF736(t *testing.T, tape etfshadow.Tape, first, end int) []byte {
	t.Helper()
	rows := tape.Bars
	tape.Bars = make(map[string][]etfshadow.Bar, len(rows))
	for s, bars := range rows {
		tape.Bars[s] = bars[first:end]
	}
	tape.AsOf = rows["SPY"][end-1].At.Add(16 * time.Hour)
	return forwardJSON(t, tape)
}

func TestBarbellForwardReplacement736(t *testing.T) {
	tape, frames, now := historyInputs736(t)
	etf90 := historyETF736(t, tape, 34, 124)
	etf91 := historyETF736(t, tape, 34, 125)
	crypto90 := forwardJSON(t, frames[:90])
	crypto91 := forwardJSON(t, frames[:91])
	crypto92 := forwardJSON(t, frames)
	revised := bytes.Replace(crypto90, []byte(`"V":"1"`), []byte(`"V":"2"`), 1)
	changedETF := bytes.Replace(etf90, []byte(`"o":103`), []byte(`"o":104`), 1)
	for _, name := range []string{fixedForwardName, inverseForwardName} {
		t.Run(name, func(t *testing.T) {
			inverse := name == inverseForwardName
			out, input := collectorScratch(t), collectorScratch(t)
			path := filepath.Join(out, name)
			run := func(etf, crypto []byte, accept bool) barbellReceipt {
				t.Helper()
				// Validate inputs independently of the publication guard.
				next, err := barbellRecord(etf, crypto, inverse, now)
				if err != nil || next.State != "active" || next.BreakerTrips != 0 {
					t.Fatalf("invalid control: %+v %v", next, err)
				}
				var before []byte
				if !accept {
					before, err = os.ReadFile(filepath.Clean(path))
					if err != nil {
						t.Fatal(err)
					}
					if bytes.Equal(before, forwardJSON(t, next)) {
						t.Fatal("refusal requires a distinct valid replacement")
					}
				}
				ep := digestFixture(t, input, "macro.json", etf)
				cp := digestFixture(t, input, "daily.json", crypto)
				args := []string{"-op", barbellForwardOp, "-etf-tape", ep, "-crypto-tape", cp, "-out", out, "-json"}
				if inverse {
					args = append(args, "-invvol")
				}
				var stdout bytes.Buffer
				err = simulateBarbellForward(args, &stdout, now)
				after, readErr := os.ReadFile(filepath.Clean(path))
				if readErr != nil {
					t.Fatal(readErr)
				}
				if accept {
					if err != nil || !bytes.Equal(after, forwardJSON(t, next)) || !bytes.Equal(bytes.TrimSpace(stdout.Bytes()), after) {
						t.Fatalf("publication failed: %v %s", err, after)
					}
				} else if err == nil || stdout.Len() != 0 || !bytes.Equal(before, after) {
					t.Fatalf("unsafe replacement: %v %s -> %s", err, before, after)
				}
				return next
			}

			old := run(etf90, crypto90, true)
			if old.BarsProcessed != 90 || old.ETFBarsProcessed != 90 || old.AsOf != frames[89].At ||
				old.CryptoFirstDate != frames[0].Bars[0].T || old.ETFFirstDate != tape.Bars["SPY"][34].At.Truncate(24*time.Hour) {
				t.Fatalf("unexpected initial receipt: %+v", old)
			}
			short := run(historyETF736(t, tape, 64, 124), crypto90, false)
			if short.AsOf != old.AsOf || short.BarsProcessed != old.BarsProcessed || short.ETFBarsProcessed != 60 ||
				short.CryptoSHA != old.CryptoSHA || !short.ETFFirstDate.After(old.ETFFirstDate) {
				t.Fatalf("wrong counterexample: %+v", short)
			}

			// Mutate one input without changing any dates or counts.
			run(changedETF, crypto90, false)
			run(etf90, revised, false)
			// On day 91, neither equal-size rolling window may replace
			// the prior history, even though the other sleeve has grown.
			rollingETF := run(historyETF736(t, tape, 35, 125), crypto91, false)
			rollingCrypto := run(etf91, forwardJSON(t, frames[1:91]), false)
			if rollingETF.ETFBarsProcessed != old.ETFBarsProcessed || !rollingETF.ETFFirstDate.After(old.ETFFirstDate) ||
				rollingCrypto.BarsProcessed != old.BarsProcessed || !rollingCrypto.CryptoFirstDate.After(old.CryptoFirstDate) {
				t.Fatal("rolling windows must isolate first-date regressions")
			}

			extended := run(etf91, crypto91, true)
			if extended.AsOf != frames[90].At || extended.ETFBarsProcessed != 91 || extended.BarsProcessed != 91 ||
				extended.CryptoFirstDate != old.CryptoFirstDate || extended.ETFFirstDate != old.ETFFirstDate {
				t.Fatalf("unexpected extension: %+v", extended)
			}
			run(etf90, crypto90, false)
			run(historyETF736(t, tape, 65, 125), crypto92, false)
			holiday := run(etf91, crypto92, true)
			if holiday.AsOf != frames[91].At || holiday.ETFBarsProcessed != 91 || holiday.BarsProcessed != 92 ||
				holiday.ETFSHA != extended.ETFSHA || holiday.ETFFirstDate != extended.ETFFirstDate {
				t.Fatalf("unexpected holiday extension: %+v", holiday)
			}
		})
	}
}

func TestReadBarbellForwardHistory736(t *testing.T) {
	tape, frames, now := historyInputs736(t)
	// Use exactly 60 ETF sessions ending on July 3. A valid prior
	// receipt must survive a later snapshot whose as_of is a holiday.
	etf := historyETF736(t, tape, 65, 125)
	valid, err := barbellRecord(etf, forwardJSON(t, frames), false, now)
	if err != nil || valid.State != "active" || valid.ETFBarsProcessed != 60 {
		t.Fatalf("control: %+v %v", valid, err)
	}
	dir := collectorScratch(t)
	root, err := etfPrivateRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	raw := forwardJSON(t, valid)
	digestFixture(t, dir, fixedForwardName, raw)
	if got, data, err := readBarbellForward(root, fixedForwardName); err != nil || got != valid || !bytes.Equal(raw, data) {
		t.Fatalf("round trip: %+v %v", got, err)
	}

	reject := func(t *testing.T, bad []byte) {
		t.Helper()
		if bytes.Equal(bad, raw) {
			t.Fatal("mutation did not change the wire")
		}
		path := digestFixture(t, dir, fixedForwardName, bad)
		if _, data, err := readBarbellForward(root, fixedForwardName); err == nil || data != nil {
			t.Fatal("invalid history was available for digest or replacement")
		}
		if err := publishBarbellForward(dir, fixedForwardName, valid, raw); err == nil {
			t.Fatal("replaced unreadable receipt")
		}
		if got, err := os.ReadFile(filepath.Clean(path)); err != nil || !bytes.Equal(got, bad) {
			t.Fatalf("invalid prior was modified: %v", err)
		}
	}
	for name, change := range map[string]func(*barbellReceipt){
		"no ETF sessions":            func(r *barbellReceipt) { r.ETFBarsProcessed = 0 },
		"negative count":             func(r *barbellReceipt) { r.ETFBarsProcessed = -1 },
		"beyond calendar":            func(r *barbellReceipt) { r.ETFBarsProcessed = 126 },
		"off by one ETF session":     func(r *barbellReceipt) { r.ETFBarsProcessed++ },
		"off by one crypto day":      func(r *barbellReceipt) { r.BarsProcessed-- },
		"zero ETF date":              func(r *barbellReceipt) { r.ETFFirstDate = time.Time{} },
		"zero crypto date":           func(r *barbellReceipt) { r.CryptoFirstDate = time.Time{} },
		"ETF exchange midnight":      func(r *barbellReceipt) { r.ETFFirstDate = tape.Bars["SPY"][65].At },
		"fractional crypto midnight": func(r *barbellReceipt) { r.CryptoFirstDate = r.CryptoFirstDate.Add(time.Nanosecond) },
		"crypto frame end":           func(r *barbellReceipt) { r.CryptoFirstDate = frames[0].At },
		"ETF earlier session": func(r *barbellReceipt) {
			r.ETFFirstDate = tape.Bars["SPY"][64].At.Truncate(24 * time.Hour)
		},
		"ETF later session": func(r *barbellReceipt) {
			r.ETFFirstDate = tape.Bars["SPY"][66].At.Truncate(24 * time.Hour)
		},
		"ETF offset same instant": func(r *barbellReceipt) {
			r.ETFFirstDate = r.ETFFirstDate.In(time.FixedZone("offset", -4*3600))
		},
		"crypto offset same instant": func(r *barbellReceipt) {
			r.CryptoFirstDate = r.CryptoFirstDate.In(time.FixedZone("offset", 3600))
		},
		"active below ETF warmup": func(r *barbellReceipt) {
			r.ETFBarsProcessed--
			r.ETFFirstDate = tape.Bars["SPY"][66].At.Truncate(24 * time.Hour)
		},
		"active below crypto warmup": func(r *barbellReceipt) {
			r.BarsProcessed = 54
			r.CryptoFirstDate = r.AsOf.AddDate(0, 0, -54)
		},
	} {
		t.Run(name, func(t *testing.T) {
			corrupt := valid
			change(&corrupt)
			reject(t, forwardJSON(t, corrupt))
		})
	}
	t.Run("legacy v1 without anchors", func(t *testing.T) {
		prefix, _, ok := bytes.Cut(raw, []byte(`,"etf_bars_processed":`))
		if !ok {
			t.Fatal("missing history fields")
		}
		reject(t, append(bytes.Clone(prefix), '}'))
	})
	for _, field := range []string{"etf_bars_processed", "crypto_first_date", "etf_first_date"} {
		t.Run("null "+field, func(t *testing.T) {
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(raw, &fields); err != nil {
				t.Fatal(err)
			}
			key := []byte(`"` + field + `":`)
			reject(t, bytes.Replace(raw, append(bytes.Clone(key), fields[field]...), append(key, "null"...), 1))
		})
	}
}

func TestForwardHistoryWarmupBoundary736(t *testing.T) {
	tape, frames, now := historyInputs736(t)
	// An ETF snapshot may already include July 3. At the prior crypto
	// cutoff it contributes just 59 sessions. Reusing the exact same
	// snapshot a day later must activate the book.
	etf := historyETF736(t, tape, 65, 125)
	dir := collectorScratch(t)
	root, err := etfPrivateRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	for _, tc := range []struct {
		days, sessions int
		state          string
	}{
		{90, 59, "warmup"},
		{91, 60, "active"},
		{92, 60, "active"},
	} {
		next, err := barbellRecord(etf, forwardJSON(t, frames[:tc.days]), false, now)
		if err != nil || next.State != tc.state || next.ETFBarsProcessed != tc.sessions ||
			next.ETFFirstDate != tape.Bars["SPY"][65].At.Truncate(24*time.Hour) {
			t.Fatalf("day %d: %+v %v", tc.days, next, err)
		}
		if err := publishBarbellForward(dir, fixedForwardName, next, forwardJSON(t, next)); err != nil {
			t.Fatal(err)
		}
		if got, _, err := readBarbellForward(root, fixedForwardName); err != nil || got != next {
			t.Fatalf("day %d round trip: %+v %v", tc.days, got, err)
		}
	}
}
