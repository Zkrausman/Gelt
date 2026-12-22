package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRiskDailyCapWire(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	s := &TelemetryServer{mux: http.NewServeMux()}
	s.setupRoutes()
	w := httptest.NewRecorder()
	s.mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/risk", nil))
	var out map[string]json.RawMessage
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || string(out["daily_cap"]) != `"100.00"` || string(out["active_positions"]) != "[]" {
		t.Fatal(w.Body.String())
	}
}

func TestReplayBalanceRetainsMissingKeys(t *testing.T) {
	var b replayBalance
	if err := json.Unmarshal([]byte(`{"Cash":"50/3"}`), &b); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(b)
	if err != nil || string(raw) != `{"BTCFees":"","Basis":"","Cash":"16.67","Fees":"","Initial":"","Qty":"","Realized":""}` {
		t.Fatal(string(raw), err)
	}
}

func TestExactReportWire(t *testing.T) {
	var b replayBalance
	if err := json.Unmarshal([]byte(`{"Cash":"50/3","Qty":9007199254740993,"realized":"-50/3","Fees":0,"BTCFees":"0.000207247"}`), &b); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(b)
	if err != nil || string(raw) != `{"BTCFees":"0.000207247","Basis":"","Cash":"16.67","Fees":"0.00","Initial":"","Qty":"9007199254740993.000000000","Realized":"-16.67"}` || b.Cash != "50/3" || b.Cash.Display() != "16.67" || b.Initial.Display() != "Unavailable" {
		t.Fatal(string(raw), b, err)
	}
	var point benchmarkPoint
	if err := json.Unmarshal([]byte(`{"at":"2025-01-01T00:00:00Z","equity":"50/3","drawdown":"-1/12"}`), &point); err != nil {
		t.Fatal(err)
	}
	raw, err = json.Marshal(point)
	if err != nil || string(raw) != `{"At":"2025-01-01T00:00:00Z","Equity":"16.67","Drawdown":"-0.08333333"}` || point.Equity.Number() != "16.667" || point.Drawdown.Percent() != "-8.33%" {
		t.Fatal(string(raw), err)
	}
	for _, bad := range []string{`{"Cash":"0","cash":"1"}`, `{"Cash":"010/3"}`, `{"Qty":null}`} {
		if err := json.Unmarshal([]byte(bad), &b); err == nil {
			t.Fatal("accepted invalid balance", bad)
		}
	}
	if err := json.Unmarshal([]byte(`{"Fees":"0"}`), &b); err != nil || b.Cash != "" || b.Qty != "" {
		t.Fatal("carried forward absent balance", b, err)
	}
	if err := json.Unmarshal([]byte(`{"Equity":"-010/3"}`), &point); err == nil {
		t.Fatal("accepted an octal numerator")
	}
	if _, err := json.Marshal(benchmarkPoint{}); err == nil {
		t.Fatal("invented missing curve value")
	}
}

func TestFleetAndAllocationWire(t *testing.T) {
	const fleet = `{"schema":"gelt.synthetic.replay.v1","source":{"mode":"replay"},"fleet":[{"strategy_id":"test","mode":"replay","bars":0,"freshness":"current","equity":"50/3","drawdown":"1/3","legs":[{"symbol":"BTC/USD","cash":"-50/3","qty":"1/3","realized":"0","extra":{"ignored":true}}]}]}`
	cards := decodeFleet([]byte(fleet))
	if cards == nil || len(*cards) != 1 || len((*cards)[0].Legs) != 1 {
		t.Fatal(cards)
	}
	card := (*cards)[0]
	leg := card.Legs[0]
	if card.Equity.String() != "16.67" || card.Drawdown.String() != "0.33333333" || leg.Cash.String() != "-16.67" || leg.Qty.String() != "0.333333333" || leg.Realized.String() != "0.00" {
		t.Fatal(card)
	}
	for _, bad := range []string{`"qty":null`, `"qty":0`, `"qty":"1/0"`, `"qty":"010/3"`, `"qty":"0","Qty":"1"`, `"missing":"1"`} {
		if decodeFleet([]byte(strings.Replace(fleet, `"qty":"1/3"`, bad, 1))) != nil {
			t.Fatal("accepted", bad)
		}
	}
	const snapshot = `{"schema":"gelt.lifecycle.snapshot.v1","mode":"replay","tier3_locked":true,"allocations":{"a":"1/3","b":0},"cash_reserve":"2/3"}`
	v := decodeAllocation([]byte(snapshot))
	if v == nil || v.Weights["a"].String() != "0.33333333" || v.Weights["b"].String() != "0.00000000" || v.Reserve.String() != "0.66666667" {
		t.Fatal(v)
	}
	for _, bad := range []string{"null", `"1/0"`, `"0.66666667"`} {
		if decodeAllocation([]byte(strings.Replace(snapshot, `"2/3"`, bad, 1))) != nil {
			t.Fatal("accepted invalid exact reserve", bad)
		}
	}
}

func TestDiagnosticWireExactBins(t *testing.T) {
	const fill = `{"Qty":"1/3","Price":"50/3","Fee":"0","PnL":`
	var f diagnosticFill
	if err := json.Unmarshal([]byte(fill+`"-1/3000000000000000000"}`), &f); err != nil {
		t.Fatal(err)
	}
	if f.bin != 3 || f.PnL == nil || f.PnL.String() != "-0.000000000000000000" || f.Qty.String() != "0.333333333333333333" || f.Price.String() != "16.666666666666666667" || f.Fee.String() != "0.000000000000000000" {
		t.Fatal(f)
	}
	if err := json.Unmarshal([]byte(fill+`null}`), &f); err != nil || f.PnL != nil {
		t.Fatal(f, err)
	}
}
