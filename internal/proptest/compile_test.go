package proptest

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"gelt/pkg/rules"
	"gelt/pkg/strategies"
)

const (
	v2 = `{"schema":"crypto-rules/v2","venue":"alpaca","symbol":"BTC/USD","timeframe":"1d","feature":"ma_pair","kind":"sma","fast":7,"slow":21,"warmup":22,"entry":"crosses_above","exit":"crosses_below","position":"LONG","target_weight":1}`
	v3 = `{"schema":"crypto-rules/v3","symbol":"ETH/USD","venue":"alpaca","timeframe":"1d","position":"LONG","target_weight":1,"feature":"donchian_channel","kind":"high_low","entry_n":2,"exit_m":1,"warmup":3,"sizing":"fixed"}`
	v4 = `{"schema":"crypto-rules/v4","venue":"alpaca","symbol":"BTC/USD","timeframe":"1d","position":"LONG","cash":"zero","stop_bp":3500,"signals":[{"kind":"rsi14","n":30,"m":55}]}`
)

func FuzzRules(f *testing.F) {
	fixture, err := os.ReadFile("../../pkg/rules/testdata/btc.json")
	if err != nil {
		f.Fatal(err)
	}
	valid := string(fixture)
	rejected := strings.Replace(valid, "BUY", "SELL", 1)
	research := strings.Replace(valid, "synthetic-only", "", 1)
	for _, seed := range []string{valid, rejected, research, "{}", "{"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, packet string) {
		if len(packet) > 4096 {
			return
		}
		var registry rules.Registry
		raw := []byte(packet)
		got := registry.Compile(raw)
		switch got.Status {
		case rules.Accepted:
			if got.Config == nil || len(got.Digest) != 64 || !json.Valid(raw) ||
				!reflect.DeepEqual(got, registry.Compile(raw)) {
				t.Fatal("accepted packet lacks a stable pinned configuration")
			}
		case rules.ResearchOnly, rules.Rejected:
			if got.Config != nil || got.Reason == "" {
				t.Fatal("invalid non-executable receipt")
			}
		default:
			t.Fatal("unknown receipt status")
		}
		if packet == valid && got.Status != rules.Accepted ||
			packet == rejected && got.Status != rules.Rejected ||
			packet == research && got.Status != rules.ResearchOnly {
			t.Fatalf("unexpected seed classification %s", got.Status)
		}
	})
}

func fuzzProfile[T any](f *testing.F, compile func([]byte) (T, error), valid string) {
	short := strings.Replace(valid, "LONG", "SHORT", 1)
	for _, seed := range []string{valid, short, "{}", "{", valid + "{}"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, packet string) {
		if len(packet) > 2048 {
			return
		}
		raw := []byte(packet)
		first, err := compile(raw)
		again, repeatErr := compile(raw)
		if (err == nil) != (repeatErr == nil) || !reflect.DeepEqual(first, again) {
			t.Fatal("unstable compilation")
		}
		if packet == valid && err != nil {
			t.Fatalf("valid profile rejected: %v", err)
		}
		if err == nil && (packet == short || packet == "{}" || !json.Valid(raw)) {
			t.Fatal("invalid profile admitted")
		}
	})
}

func FuzzCompileV4(f *testing.F)      { fuzzProfile(f, rules.CompileV4, v4) }
func FuzzCompileDailyV2(f *testing.F) { fuzzProfile(f, strategies.CompileDaily, v2) }
func FuzzCompileDailyV3(f *testing.F) { fuzzProfile(f, strategies.CompileDailyV3, v3) }
