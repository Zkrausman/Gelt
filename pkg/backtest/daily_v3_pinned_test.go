//go:build gelt_pinned_daily

package backtest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// Run the original proxy on every independent calendar fold. Neither the
// private bars nor dated targets are written to the checkout.
func TestDailyV3Pinned519(t *testing.T) {
	cache := os.Getenv("GELT_519_CACHE")
	if cache == "" {
		t.Fatal("set GELT_519_CACHE to the private #337 cache")
	}
	cmd := exec.Command("python3", "-IBS", "-c", `
import sys,json
sys.path.insert(0,"benchmark519")
import benchmark as b
gaps=[]
tapes=b.load(b.Path(sys.argv[1]),gaps)
assert not gaps
for symbol,tape in tapes.items():
 for year in range(2022,2027):
  start=b.date(year,1,1)
  stop=min(b.LAST,b.date(year,12,31))
  dates=[start+i*b.DAY for i in range(-152,(stop-start).days+1)]
  bars=[dict(Symbol=symbol,Day=b.stamp(d),Open=tape[d]["o"],High=tape[d]["h"],Low=tape[d]["l"],Close=tape[d]["c"]) for d in dates]
  data=[{k:b.F(tape[d][k]) for k in "ohlc"} for d in dates]
  brk,channel=bytearray(),bytearray()
  long=False
  for i in range(152,len(data)):
   _,targets=b.targets(data[i-152:i-1],long)
   long=bool(targets[b.RULES.index("donchian")])
   brk.append(int(targets[b.RULES.index("brk150")]))
   channel.append(long)
  import base64
  print(json.dumps(dict(Bars=bars,Breakout=base64.b64encode(brk).decode(),Channel=base64.b64encode(channel).decode())))
`, cache)
	out, err := cmd.Output()
	if err != nil {
		if e, ok := err.(*exec.ExitError); ok {
			t.Log(string(e.Stderr))
		}
		t.Fatal(err)
	}
	decoder := json.NewDecoder(bytes.NewReader(out))
	for _, symbol := range []string{"BTC/USD", "ETH/USD"} {
		for year := 2022; year <= 2026; year++ {
			var f struct {
				Bars              []DailyPriceV3
				Breakout, Channel []byte
			}
			if err := decoder.Decode(&f); err != nil {
				t.Fatal(err)
			}
			packet := fmt.Sprintf(v3Packet, symbol, 150, 151)
			channel := strings.Replace(fmt.Sprintf(v3Packet, symbol, 20, 21), `"close"`, `"high_low","exit_m":10`, 1)
			for p, want := range map[string][]byte{packet: f.Breakout, channel: f.Channel} {
				r := compileV3(t, p)
				steps, a, err := ReplayDailyV3(r, f.Bars, 152, 5)
				if err != nil {
					t.Fatal(err)
				}
				_, b, err := ReplayDailyV3(r, f.Bars, 152, 5)
				if err != nil || a != b {
					t.Fatalf("digest mismatch %v", err)
				}
				got := make([]byte, len(steps))
				for i, s := range steps {
					if s.WeightBP != 0 && s.WeightBP != 10000 || s.Decision.Long != (s.WeightBP == 10000) {
						t.Fatal("fixed sizing disagrees with signal")
					}
					if s.Decision.Long {
						got[i] = 1
					}
				}
				if !bytes.Equal(got, want) {
					t.Fatalf("%s %d proxy mismatch for %s", symbol, year, p)
				}
			}
		}
	}
}
