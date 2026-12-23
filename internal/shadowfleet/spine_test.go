//go:build linux

package shadowfleet

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const shadowDaily = `{"version":1,"strategy_id":"solo","fee_bps":25,"slippage_bps":5,"starting_cash":"10000","rules":[{"schema":"crypto-rules/v4","venue":"alpaca","symbol":"LINK/USD","timeframe":"1Day","position":"LONG","cash":"zero","stop_bp":0,"signals":[{"kind":"momentum","n":1,"m":0}]}]}`

func TestSpineCapacity(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "link.json"), []byte(shadowDaily))
	if _, err := parse([]byte(shadowDaily), "live-forward"); err == nil {
		t.Fatal("accepted offline v4 for forward use")
	}
	s, err := NewSpine(dir)
	if err != nil {
		t.Fatal(err)
	}
	var bars []Bar
	start := time.Date(2010, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := range 3651 {
		bars = append(bars, Bar{"LINK/USD", start.Add(time.Duration(i) * day), "10", "10", "10", "10", "100"})
	}
	if s.Validate(bars[:3650], day) != nil || s.Validate(bars, day) == nil || s.Validate(bars[:1], time.Hour) == nil {
		t.Fatal("incorrect interval or limit")
	}
	bars[1].T = bars[2].T
	if s.Validate(bars[:3], day) == nil {
		t.Fatal("gap")
	}
	bars[1].T = start.Add(day)
	bars[1].Symbol = "LTC/USD"
	if s.Validate(bars[:2], day) == nil {
		t.Fatal("mismatched symbol")
	}
	bars[0].T = time.Now().UTC().Truncate(day)
	if s.Validate(bars[:1], day) == nil {
		t.Fatal("open bar")
	}
	for i := range 16 {
		raw := strings.Replace(shadowDaily, "solo", fmt.Sprintf("extra-%d", i), 1)
		write(t, filepath.Join(dir, fmt.Sprintf("%d.json", i)), []byte(raw))
	}
	if _, err = NewSpine(dir); err == nil {
		t.Fatal("17 strategies")
	}
}

func TestSpineStrictBars(t *testing.T) {
	const bar = `{"Symbol":"AVAX/USD","T":"2024-01-01T02:00:00Z","O":"10","H":"10","L":"10","C":"10","V":"0","Timeframe":"1Hour","Closed":true}`
	if _, interval, err := DecodeBars([]byte("[" + bar + "]")); err != nil || interval != time.Hour {
		t.Fatal(err)
	}
	for _, bad := range []string{
		strings.Replace(bar, "true", "false", 1), strings.Replace(bar, "true", "null", 1),
		strings.Replace(bar, "02:00", "02:01", 1), strings.Replace(bar, "AVAX", "DOGE", 1),
		strings.Replace(bar, `"O":`, `"o":"9","O":`, 1), strings.Replace(bar, `"H":"10"`, `"H":"9"`, 1),
		bar + "," + strings.Replace(bar, "1Hour", "1Day", 1),
	} {
		if _, _, err := DecodeBars([]byte("[" + bad + "]")); err == nil {
			t.Fatal(bad)
		}
	}
}

func TestSpineJournalCausality(t *testing.T) {
	loader := t.TempDir()
	write(t, filepath.Join(loader, "rule.json"), []byte(shadowDaily))
	start := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	var bars []Bar
	for i, price := range []string{"10", "11", "10", "10", "10"} {
		bars = append(bars, Bar{"LINK/USD", start.Add(time.Duration(i) * day), price, price, price, price, "1"})
	}
	var prefix []byte
	for _, n := range []int{4, 5} {
		raw, err := json.Marshal(bars[:n])
		if err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		tape := filepath.Join(dir, "bars.json")
		write(t, tape, raw)
		o := Options{Mode: "replay", Tape: tape, Manifests: loader, Dir: filepath.Join(dir, "baseline")}
		states, err := Run(t.Context(), o)
		if err != nil || len(states) != 1 {
			t.Fatal(err, states)
		}
		s, err := NewSpine(loader)
		if err != nil {
			t.Fatal(err)
		}
		output := filepath.Join(dir, "spine")
		_, err = s.Walk(t.Context(), output, "synthetic", bars[:n], func([]State, [][]byte) error { return nil })
		if err != nil {
			t.Fatal(err)
		}
		journal := read(t, filepath.Join(output, "solo.jsonl"))
		if !bytes.Equal(journal, read(t, filepath.Join(o.Dir, "solo.jsonl"))) || !bytes.HasPrefix(journal, prefix) {
			t.Fatal("journal drift")
		}
		if n == 4 && !bytes.Contains(journal, []byte(`"Side":"buy"`)) {
			t.Fatal("missing D-2 trade")
		}
		prefix = journal
	}
}

func TestSimulatedAllocationCloses(t *testing.T) {
	const breakout = `{"schema":"crypto-rules/v5.2","venue":"alpaca","symbols":["SOL/USD"],"timeframe":"1h","position":"LONG","cash":"zero","feature":"donchian_breakout_vol","window":5,"band_mult_bps":0,"vol_cap_bps":0,"top_k":0,"sizing":"rv20","target_vol_bps":25,"stop":"atr_trail","atr_period":4,"atr_mult_bps":15000}`
	regime := strings.NewReplacer("v5.1", "v5.2", "momentum_rotation", "regime_trend_filter",
		`"top_k":2`, `"top_k":1,"vol_cap_bps":1000`).Replace(hotRotation)
	for _, tf := range []string{"1h", "1d"} {
		t.Run(tf, func(t *testing.T) {
			dir := t.TempDir()
			r := new(ManifestRegistry)
			for id, rule := range map[string]string{"channel": breakout, "regime": regime, "rotation": hotRotation} {
				raw := hotManifest(id, strings.Replace(rule, "1h", tf, 1))
				write(t, filepath.Join(dir, id+".json"), raw)
				if _, err := parse(raw, "live-forward"); err == nil {
					t.Fatal("allocation manifest reached the legacy feed")
				}
			}
			if got := syncHot(t, r, dir); got.Err != nil || len(got.Added) != 3 {
				t.Fatal(got)
			}
			interval := map[string]time.Duration{"1h": time.Hour, "1d": day}[tf]
			start := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
			for i := range 21 {
				open := start.Add(time.Duration(i) * interval)
				for _, b := range r.Snapshot() {
					symbols := b.Symbols()
					var bars []Bar
					for _, symbol := range symbols {
						price := "100"
						if i == 20 {
							switch symbol {
							case "BTC/USD", "ETH/USD":
								price = "101"
							case "SOL/USD":
								price = "110"
								if b.ID() == "channel" {
									// A breakout smaller than a binary floating-point ULP.
									price = "100.000000000000000001"
								}
							}
						}
						bars = append(bars, Bar{symbol, open, "100", price, "100", price, "1"})
					}
					got, err := b.Observe(bars, open.Add(interval))
					if err != nil || got.Event != nil || len(got.Targets) != len(symbols) {
						t.Fatal(b.ID(), got, err)
					}
					for j, target := range got.Targets {
						want := 0
						if i == 20 && symbols[j] == "SOL/USD" {
							want = map[string]int{"channel": 10000, "regime": 1147, "rotation": 573}[b.ID()]
						}
						if i == 20 && symbols[j] == "BTC/USD" && b.ID() == "rotation" {
							want = 5000
						}
						if target.Symbol != symbols[j] || target.Weight != want || target.Stopped {
							t.Fatalf("%s close %d: got %+v, want %s %d", b.ID(), i, target, symbols[j], want)
						}
					}
				}
			}
		})
	}
}
