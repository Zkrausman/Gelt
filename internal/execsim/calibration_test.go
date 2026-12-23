package execsim

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"gelt/internal/money"
)

func inventedFill(symbol, side, price, fee, model string) string {
	return fmt.Sprintf(`{"symbol":%q,"side":%q,"decision_price":"100","fill_price":%s,"fee_bps":%s,"modeled_one_way_bps":%s,"filled_at":"2026-01-01T01:00:00+01:00"}`, symbol, side, price, fee, model)
}

func TestCalibration(t *testing.T) {
	input := strings.Join([]string{
		inventedFill("SOL/USD", "sell", "99.89", "40", "40"),
		inventedFill("BTC/USD", "buy", "100.1", "25", "25"),
		inventedFill("ETH/USD", "sell", "99.899999999999999999", "25", "25"),
		inventedFill("LINK/USD", "buy", "99", "2", "40"),
		inventedFill("LTC/USD", "sell", "101", "0", "40"),
		inventedFill("AVAX/USD", "buy", "100", "0", "0"),
	}, "\n")
	r, err := Calibrate(strings.NewReader(input))
	if err != nil || !slices.Equal(r.Breached, []string{"ETH/USD", "SOL/USD"}) {
		t.Fatal(r, err)
	}
	for symbol, floor := range map[string]string{"SOL/USD": "51", "BTC/USD": "35", "ETH/USD": "35.0000000000000001", "LINK/USD": "40", "LTC/USD": "40", "AVAX/USD": "40"} {
		if r.Recommended[symbol].String() != floor {
			t.Fatal(symbol, r)
		}
	}
	if r.Observations["LINK/USD"].Realized.String() != "-98" || r.Observations["BTC/USD"].Drift.String() != "10" {
		t.Fatal(r)
	}
}

func TestCalibrationRollingExact(t *testing.T) {
	fill := inventedFill("BTC/USD", "buy", "100", "0", "0")
	first := inventedFill("BTC/USD", "buy", "120", "0", "0")
	raw := first + "\n" + strings.Repeat(fill+"\n", 19) + inventedFill("BTC/USD", "sell", "98", "0", "0")
	r, err := Calibrate(strings.NewReader(raw))
	obs := r.Observations["BTC/USD"]
	if err != nil || obs.Count != 20 || obs.Drift.String() != "10" || len(r.Breached) != 0 || r.Recommended["BTC/USD"] != money.Int(25) {
		t.Fatal(r, err)
	}
	recurring := strings.Replace(inventedFill("ETH/USD", "buy", "4", "0", "25"), `"100"`, `"3"`, 1)
	r, err = Calibrate(strings.NewReader(recurring))
	if err != nil || r.Recommended["ETH/USD"].String() != "10000/3" || r.Observations["ETH/USD"].Drift.Fixed(2) != "3308.33" {
		t.Fatal(r, err)
	}
}

func TestCalibrationInvalid(t *testing.T) {
	good := inventedFill("BTC/USD", "buy", "101", "2", "25")
	bad := []string{"", "\n", "{}", good + good, good + "\n{}", strings.Repeat(" ", 65536) + good, strings.Repeat(good+"\n", 30000), good + "\n" + strings.Replace(good, "2026", "2025", 1)}
	for _, change := range [][2]string{
		{"BTC/USD", ""}, {"BTC/USD", "OTHER"}, {"buy", "BUY"}, {"101", "0"}, {"101", "-1"}, {"101", "null"}, {`"100"`, "0"}, {`"100"`, "-1"},
		{`"fee_bps":2`, `"fee_bps":-1`}, {`"fee_bps":2,`, ""}, {`"fee_bps":2`, `"fee_bps":null`}, {"25", "-1"}, {"25", "1e309"},
		{"2026-01-01", "2026-02-31"}, {"01:00:00", "01:00:00.1234567891"}, {`{`, `{"unknown":1,`}, {`{`, `{"side":"buy",`}, {"side", "Side"},
	} {
		bad = append(bad, strings.Replace(good, change[0], change[1], 1))
	}
	for i, line := range bad {
		if got, err := Calibrate(strings.NewReader(line)); err == nil || got.Schema != "" {
			t.Fatalf("accepted case %d", i)
		}
	}
}
