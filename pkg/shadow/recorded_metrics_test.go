package shadow

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"gelt/internal/money"
)

func TestRecordedMetricsReplayPreservesSharedReader(t *testing.T) {
	data := []byte(`[{"id":"trade","status":"CLOSED","quantity":1,"entry_price":10,"market_price":11,"fill_price":10.5,"slippage_usd":0.5,"pnl_usd":2,"entry_time":"2026-08-20T14:00:00Z","exit_time":"2026-08-20T15:00:00Z","exit_price":10.5}]`)
	path := filepath.Join(t.TempDir(), "shadow.json")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	parsed, err := ReplayRecordedStatus(data)
	if err != nil || len(parsed) != 1 {
		t.Fatalf("parse: %v %v", parsed, err)
	}
	loaded, err := NewStore(path, "").LoadRecordedStatus()
	if err != nil || !reflect.DeepEqual(parsed, loaded) {
		t.Fatalf("load diverged: %v %v", loaded, err)
	}
	e := parsed[0]
	if e.RecordedSlippageUSD == nil || *e.RecordedSlippageUSD != money.MustParse("0.5") || e.SlippageUSD != money.MustParse("0.5") || e.RecordedPnLUSD == nil || *e.RecordedPnLUSD != money.Int(2) {
		t.Fatalf("recorded metrics lost: %+v", e)
	}
}

func TestRecordedMetricsSyntheticHistoricalPlaceholders(t *testing.T) {
	for _, name := range []string{"m4-synthetic-shadow-journal.json.fixture", "m10-synthetic-shadow-journal.json.fixture"} {
		data, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		entries, err := ReplayRecordedStatus(data)
		if err != nil || len(entries) == 0 {
			t.Fatalf("replay %s: %v", name, err)
		}
		for _, e := range entries {
			if e.RecordedSlippageUSD != nil {
				t.Fatalf("placeholder %s gained slippage", e.ID)
			}
		}
	}
}
