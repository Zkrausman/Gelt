package barbellpaper

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

func washRow(at, symbol, side, qty, price string) washTrade {
	ts, err := time.Parse(time.RFC3339, at)
	if err != nil {
		panic(err)
	}
	return washTrade{ts, symbol, side, qty, price}
}

func checkWash(t *testing.T, groups [][]string, trades []washTrade, total string, matches ...WashSaleMatch) {
	t.Helper()
	raw, err := json.Marshal(washFixture{"gelt.synthetic.wash_sale.v1", true, groups, trades})
	if err != nil {
		t.Fatal(err)
	}
	got, err := AuditWashSales(raw)
	if err != nil || !got.Locked || got.Model != "hypothetical_fifo" || got.Risk != (len(matches) > 0) ||
		got.DisallowedLoss != total || got.BasisAdjustment != total ||
		!reflect.DeepEqual(got.Matches, append([]WashSaleMatch{}, matches...)) {
		t.Fatalf("got %+v, %v, want %s and %+v", got, err, total, matches)
	}
}

func TestWashSaleFirstTimestamp(t *testing.T) {
	first := washRow("0001-01-01T00:00:00Z", "BIL", "buy", "1", "100")
	checkWash(t, nil, []washTrade{first}, "0.00")
	raw, err := json.Marshal(washFixture{"gelt.synthetic.wash_sale.v1", true, nil, []washTrade{first, first}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := AuditWashSales(raw); err == nil {
		t.Fatal("accepted tied zero timestamps")
	}
}

func TestWashSaleCalendar(t *testing.T) {
	base := washRow("2023-12-01T12:00:00Z", "BTC/USD", "buy", "2", "101")
	sale := washRow("2024-02-29T12:00:00Z", "BTC/USD", "sell", "2", "98.75")
	for _, tc := range []struct {
		at   string
		risk bool
	}{
		{"2024-01-29T23:59:59Z", false},
		{"2024-01-30T00:00:00Z", true},
		{"2024-02-29T11:59:59Z", true},
		{"2024-02-29T12:00:01Z", true},
		{"2024-03-30T23:59:59Z", true},
		{"2024-03-31T00:00:00Z", false},
	} {
		t.Run(tc.at, func(t *testing.T) {
			replacement := washRow(tc.at, "BTC/USD", "buy", "0.5", "90")
			rows := []washTrade{base, sale, replacement}
			sell, buy := 2, 3
			if replacement.At.Before(sale.At) {
				rows[1], rows[2] = rows[2], rows[1]
				sell, buy = 3, 2
			}
			if tc.risk {
				checkWash(t, nil, rows, "1.125", WashSaleMatch{1, sell, buy, "0.5", "1.125"})
			} else {
				checkWash(t, nil, rows, "0.00")
			}
		})
	}
}

func TestWashSaleGroupsAndGains(t *testing.T) {
	rows := []washTrade{
		washRow("2024-01-01T00:00:00Z", "BIL", "buy", "1", "100"),
		washRow("2024-01-02T00:00:00Z", "BIL", "sell", "1", "99"),
		washRow("2024-01-03T00:00:00Z", "SGOV", "buy", "2", "99"),
	}
	checkWash(t, nil, rows, "0.00")
	groups := [][]string{{"BIL", "SGOV"}}
	checkWash(t, groups, rows, "1.00", WashSaleMatch{1, 2, 3, "1", "1.00"})
	for _, price := range []string{"100", "101"} {
		rows[1].Price = price
		checkWash(t, groups, rows, "0.00")
	}
}

func TestWashSaleRemoveWholeSaleBeforeMatching(t *testing.T) {
	rows := []washTrade{
		washRow("2024-01-01T00:00:00Z", "BIL", "buy", "1", "103"),
		washRow("2024-01-02T00:00:00Z", "BIL", "buy", "1", "90"),
		washRow("2024-01-03T00:00:00Z", "BIL", "sell", "2", "100"),
	}
	checkWash(t, nil, rows, "0.00")
	rows[2].Qty = "1.75"
	checkWash(t, nil, rows, "0.75", WashSaleMatch{1, 3, 2, "0.25", "0.75"})
}

func TestWashSaleSplitCarryAndNoReuse(t *testing.T) {
	rows := []washTrade{
		washRow("2023-12-01T00:00:00Z", "BIL", "buy", "1", "104"),
		washRow("2023-12-02T00:00:00Z", "BIL", "buy", "2", "102"),
		washRow("2024-02-01T00:00:00Z", "SGOV", "buy", "0.25", "98"),
		washRow("2024-02-02T00:00:00Z", "BIL", "sell", "1.5", "100"),
		washRow("2024-02-03T00:00:00Z", "BIL", "sell", "1.5", "101"),
		washRow("2024-02-04T00:00:00Z", "SGOV", "buy", "2", "100"),
	}
	groups := [][]string{{"SGOV", "BIL"}}
	want := []WashSaleMatch{
		{1, 4, 3, "0.25", "1.00"}, {1, 4, 6, "0.75", "3.00"},
		{2, 4, 6, "0.5", "1.00"}, {2, 5, 6, "0.75", "0.75"},
	}
	checkWash(t, groups, rows, "5.75", want...)
	// After expiry of the unmatched 0.75, sell through the first adjusted
	// slice of buy 6 and part of its second slice. Leave the tail unsold.
	rows = append(rows,
		washRow("2024-04-01T00:00:00Z", "SGOV", "sell", "1.25", "101.5"),
		washRow("2024-04-02T00:00:00Z", "BIL", "buy", "3", "99"))
	checkWash(t, groups, rows, "7.875", append(want,
		WashSaleMatch{3, 7, 8, "0.25", "0.125"},
		WashSaleMatch{6, 7, 8, "0.75", "1.875"},
		WashSaleMatch{6, 7, 8, "0.25", "0.125"})...)
}

func TestWashSaleSubcentPartialCarry(t *testing.T) {
	rows := []washTrade{
		washRow("2024-01-01T00:00:00Z", "ETH/USD", "buy", "0.000000001", "1.000000001"),
		washRow("2024-01-02T00:00:00Z", "ETH/USD", "sell", "0.000000001", "1"),
		washRow("2024-01-03T00:00:00Z", "ETH/USD", "buy", "1", "1"),
		washRow("2024-01-04T00:00:00Z", "ETH/USD", "sell", "1", "1"),
		washRow("2024-01-05T00:00:00Z", "ETH/USD", "buy", "1", "1"),
	}
	checkWash(t, nil, rows, "0.000000000000000002",
		WashSaleMatch{1, 2, 3, "0.000000001", "0.000000000000000001"},
		WashSaleMatch{3, 4, 5, "0.000000001", "0.000000000000000001"})
}

func TestWashSaleReject(t *testing.T) {
	const raw = `{"schema":"gelt.synthetic.wash_sale.v1","tier3_locked":true,"equivalence_groups":[["BIL","SGOV"]],"trades":[
		{"at":"2024-01-01T00:00:00Z","symbol":"BIL","side":"buy","qty":"1","price_usd":"100"},
		{"at":"2024-01-02T00:00:00Z","symbol":"BIL","side":"sell","qty":"1","price_usd":"99"}]}`
	if _, err := AuditWashSales([]byte(raw)); err != nil {
		t.Fatal(err)
	}
	for _, tc := range [][2]string{
		{"true", "false"}, {"true", `false,"tier3_locked":true`}, {"true", `true,"extra":1`},
		{"v1", "v2"}, {`["BIL","SGOV"]`, `["BIL"]`}, {`["BIL","SGOV"]`, `["BIL","BIL"]`},
		{`["BIL","SGOV"]`, `["BIL","SPY"],["SPY","SGOV"]`}, {"SGOV", "sgov"},
		{"2024-01-02", "2024-01-01"}, {"2024-01-02", "2023-01-01"}, {"2024-01-02", "2024-02-31"},
		{"00Z", "00+01:00"}, {`"buy"`, `"BUY"`}, {`"symbol":"BIL"`, `"symbol":"SGOV"`},
		{`"symbol":"BIL"`, `"symbol":"BIL "`}, {`"qty":"1"`, `"qty":"0.9"`},
		{`"qty":"1"`, `"qty":"-1"`}, {`"qty":"1"`, `"qty":"0"`}, {`"qty":"1"`, `"qty":1`},
		{`"100"`, `"-100"`}, {`"100"`, `"0"`}, {`"100"`, `"1e2"`}, {`"100"`, `"1.0000000001"`},
		{`"99"`, `"99","qty":"1"`}, {`}]}`, `}]}{}`},
	} {
		mutated := strings.Replace(raw, tc[0], tc[1], 1)
		if got, err := AuditWashSales([]byte(mutated)); err == nil || !reflect.DeepEqual(got, WashSaleAudit{}) {
			t.Errorf("accepted %q -> %q: %+v", tc[0], tc[1], got)
		}
	}
}
