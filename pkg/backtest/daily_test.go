package backtest

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"reflect"
	"testing"

	"gelt/pkg/strategies"
)

const dailySMA = `{"schema":"crypto-rules/v2","venue":"alpaca","symbol":"BTC/USD","timeframe":"1d",
"feature":"ma_pair","kind":"sma","fast":20,"slow":100,"warmup":101,"entry":"above",
"exit":"at_or_below","position":"LONG","target_weight":1}`

func TestDailyBenchmark519(t *testing.T) {
	rule, err := strategies.CompileDaily([]byte(dailySMA))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := exec.Command("python3", "-I", "-S", "-B", "testdata/daily_oracle.py").CombinedOutput()
	if err != nil {
		t.Fatalf("%v %s", err, raw)
	}
	for _, line := range bytes.Split(bytes.TrimSpace(raw), []byte("\n")) {
		var ref struct {
			Bars []DailyPrice
			Slip int
			Path []DailyStep
		}
		if err := json.Unmarshal(line, &ref); err != nil {
			t.Fatal(err)
		}
		got, digest, err := ReplayDaily(rule, ref.Bars, 152, ref.Slip)
		if err != nil || len(got) != len(ref.Path) || len(got) == 0 {
			t.Fatalf("fold length %d: %v", len(got), err)
		}
		for i, want := range ref.Path {
			if got[i] != want {
				t.Fatalf("step %d at %d bp: %+v want %+v", i, ref.Slip, got[i], want)
			}
		}
		again, next, err := ReplayDaily(rule, ref.Bars, 152, ref.Slip)
		if err != nil || next != digest || !reflect.DeepEqual(got, again) {
			t.Fatal("unstable replay")
		}
		t.Logf("%v %d bp %d steps %x", got[0].Day, ref.Slip, len(got), digest)
		if _, _, err := ReplayDaily(rule, ref.Bars, 101, ref.Slip); err == nil {
			t.Fatal("only 100 eligible closes")
		}
		ref.Bars[151].Close = "99999999"
		changed, _, err := ReplayDaily(rule, ref.Bars, 152, ref.Slip)
		if err != nil || changed[0] != got[0] {
			t.Fatal("used D-1 at D open")
		}
	}
}
