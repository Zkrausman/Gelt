//go:build linux

package shadow_e2e

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"gelt/internal/execsim"
	"gelt/internal/money"
	"gelt/internal/shadowfleet"
	"gelt/internal/wiring"
	"gelt/pkg/notify"
	"gelt/pkg/risk"
	"gelt/pkg/store"
)

func options(t *testing.T) shadowfleet.Options {
	// Keep synthetic journals in the system temp directory. Go 1.26
	// redirects testing.TempDir to the compiler's disk cache via GOTMPDIR.
	dir, err := os.MkdirTemp("", "shadow-e2e-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Error(err)
		}
	})
	return shadowfleet.Options{Mode: "replay", Dir: dir, Manifests: "testdata/manifests", Tape: "testdata/bars.json"}
}

type noNetwork struct{ t *testing.T }

func (n noNetwork) RoundTrip(*http.Request) (*http.Response, error) {
	n.t.Error("unexpected HTTP request")
	return nil, errors.New("offline")
}

func TestShadowFleet(t *testing.T) {
	old := http.DefaultTransport
	http.DefaultTransport = noNetwork{t}
	defer func() { http.DefaultTransport = old }()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	o := options(t)
	result, err := wiring.Replay(ctx, o)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.States) != 2 || result.States[0].Bars != 20 || result.States[1].Bars != 20 {
		t.Fatal(result.States)
	}
	root := filepath.Join(o.Dir, "spine")
	verifyLedger(t, root)
	verifySimulation(t, root)
	verifyConsole(t, result.Console)
	if _, err = wiring.Replay(ctx, o); err == nil {
		t.Fatal("reused a private run")
	}
	if err = ctx.Err(); err != nil {
		t.Fatal(err)
	}
}

func verifyLedger(t *testing.T, root string) {
	t.Helper()
	db, err := store.OpenFleetStore(filepath.Join(root, "fleet.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	var rows bytes.Buffer
	if err = db.ExportJSONL(t.Context(), &rows); err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for line := range bytes.Lines(rows.Bytes()) {
		var row map[string]any
		if err = json.Unmarshal(line, &row); err != nil {
			t.Fatal(err)
		}
		table, _ := row["table"].(string)
		counts[table]++
		switch table {
		case "fills":
			btc := row["strategy_id"] == "btc-short-window"
			if row["bar_ts"] != "2025-01-05T00:00:00Z" || row["side"] != "buy" || row["fee_usd"] != "25" ||
				btc && (row["symbol"] != "BTC/USD" || row["qty"] != "0.958655287" || row["price"] != "10405.2" || row["slippage_usd"] != "4.9850074924") ||
				!btc && (row["symbol"] != "ETH/USD" || row["qty"] != "95.865528774" || row["price"] != "104.052" || row["slippage_usd"] != "4.985007496248") {
				t.Fatal(row)
			}
		case "lifecycle_receipts":
			if row["reason_code"] != "INSUFFICIENT_EVIDENCE" || row["from_stage"] != "shadow_active" || row["to_stage"] != "shadow_active" {
				t.Fatal(row)
			}
		}
	}
	if !reflect.DeepEqual(counts, map[string]int{"strategies": 2, "market_bars": 40, "virtual_books": 2, "equity_points": 40, "fills": 2, "lifecycle_receipts": 40}) {
		t.Fatal(counts)
	}
	b, err := db.Book(t.Context(), "btc-short-window")
	if err != nil || b.Equity.String() != "11407.9979153" || b.Drawdown.String() != "0.00299850152" || b.Qty.String() != "0.958655287" {
		t.Fatal(b, err)
	}
}

func verifySimulation(t *testing.T, root string) {
	t.Helper()
	f, err := os.Open(filepath.Join(root, "diagnostics.jsonl")) // #nosec G304 -- temp replay output
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	lines := bufio.NewScanner(f)
	reports, closes := 0, 0
	for lines.Scan() {
		var row struct {
			execsim.Report
			Stress []risk.GovernorStress
		}
		if err = json.Unmarshal(lines.Bytes(), &row); err != nil {
			t.Fatal(err)
		}
		if len(row.Stress) > 0 {
			if len(row.Stress) != 3 || row.Stress[2].ShockBPS != money.Int(-6000) || closes == 0 && row.Stress[0].StressedEquity.String() != "20001.657976" {
				t.Fatal(row.Stress)
			}
			closes++
			continue
		}
		if row.Schema != "gelt.execsim.shortfall.v1" || row.Spread != money.Int(5) || row.Sim != money.Int(-5).Sub(row.Fee) || row.Actual != nil || row.Fill.Fee == nil || *row.Fill.Fee != money.Int(25) {
			t.Fatal(row)
		}
		if row.Symbol == "BTC/USD" && row.Sim.String() != "-374812593655/12462518731" {
			t.Fatal(row)
		}
		reports++
	}
	if lines.Err() != nil || reports != 2 || closes != 20 {
		t.Fatal(lines.Err(), reports, closes)
	}
}

func verifyConsole(t *testing.T, h http.Handler) {
	t.Helper()
	call := func(method, path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(method, path, nil))
		return w
	}
	if call("POST", "/api/state").Code != 405 || call("GET", "/api/orders").Code != 404 {
		t.Fatal("unexpected control route")
	}
	out := call("GET", "/api/state")
	var view struct {
		Fleet []struct {
			Equity, Drawdown money.WireDecimal
			Legs             []struct {
				Cash, Qty, Realized money.WireDecimal
				Unit                string
			}
		}
		Lifecycle struct {
			Locked  bool `json:"tier3_locked"`
			Reserve money.WireDecimal
			Recent  []json.RawMessage
		}
		Alerts []struct {
			notify.Event
			Timestamp time.Time
		}
	}
	if out.Code != 200 || regexp.MustCompile(`-?[0-9]+/[0-9]+`).Match(out.Body.Bytes()) || json.Unmarshal(out.Body.Bytes(), &view) != nil {
		t.Fatal(out.Body.String())
	}
	if len(view.Fleet) != 2 || !view.Lifecycle.Locked || view.Lifecycle.Reserve.String() != "1.00000000" || len(view.Lifecycle.Recent) != 20 || len(view.Alerts) != 20 {
		t.Fatal(out.Body.String())
	}
	for i, card := range view.Fleet {
		if card.Equity.String() != "11408.00" || card.Drawdown.String() != "0.00299850" || len(card.Legs) != 1 || card.Legs[0].Qty.String() != []string{"0.958655287", "95.865528774"}[i] || card.Legs[0].Unit != []string{"BTC", "ETH"}[i] {
			t.Fatal(card)
		}
	}
	a := view.Alerts[0]
	if a.Timestamp.IsZero() || a.Type != notify.DailyDigest || a.Message != "synthetic daily close 2025-01-21T00:00:00Z" || notify.Redact(a.Message) != a.Message || notify.Redact("api_key=synthetic-secret") != "[redacted]" {
		t.Fatal(a)
	}
}

func TestFailClosed(t *testing.T) {
	o := options(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := wiring.Replay(ctx, o); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	expired, stop := context.WithDeadline(t.Context(), time.Unix(1, 0))
	defer stop()
	if _, err := wiring.Replay(expired, o); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(o.Dir, "spine")); !os.IsNotExist(err) {
		t.Fatal("stopped replay created state")
	}
	for _, tc := range []struct {
		days          int
		price, reason string
	}{{5, "8000", "TRIP_BREAKER"}, {7, "8000", "TRIP_BREAKER"}, {7, "10400", "recurring exact"}} {
		o = options(t)
		data, err := os.ReadFile(o.Tape) // #nosec G304 -- test fixture
		var bars []shadowfleet.Bar
		if err != nil || json.Unmarshal(data, &bars) != nil {
			t.Fatal(err)
		}
		bars = bars[:2*tc.days]
		b := &bars[len(bars)-2]
		b.L, b.C = tc.price, tc.price
		raw, err := json.Marshal(bars)
		if err != nil {
			t.Fatal(err)
		}
		o.Tape = filepath.Join(t.TempDir(), "loss.json")
		if err = os.WriteFile(o.Tape, raw, 0600); err != nil {
			t.Fatal(err)
		}
		result, err := wiring.Replay(t.Context(), o)
		if err == nil || !strings.Contains(err.Error(), tc.reason) || result.Console != nil || result.Summary != nil {
			t.Fatalf("%s: %v", tc.reason, err)
		}
		if _, statErr := os.Stat(filepath.Join(o.Dir, "spine", "reports")); !os.IsNotExist(statErr) {
			t.Fatalf("rejected replay published reports: %v", statErr)
		}
		verifyRejectedTick(t, filepath.Join(o.Dir, "spine"), tc.days, tc.reason == "TRIP_BREAKER")
	}
}

func TestGapAndSingleSymbolConstraint(t *testing.T) {
	o := options(t)
	data, err := os.ReadFile(o.Tape) // #nosec G304 -- fixture
	if err != nil {
		t.Fatal(err)
	}
	gap, err := os.CreateTemp(t.TempDir(), "gap-*.json")
	if err != nil {
		t.Fatal(err)
	}
	_, err = gap.Write(bytes.ReplaceAll(data, []byte("2025-01-02"), []byte("2025-01-03")))
	if err = errors.Join(err, gap.Close()); err != nil {
		t.Fatal(err)
	}
	o.Tape = gap.Name()
	if _, err = wiring.Replay(t.Context(), o); err == nil || !strings.Contains(err.Error(), "feed gap") {
		t.Fatal(err)
	}
	log, err := os.ReadFile(filepath.Join(o.Dir, "spine", "alerts.jsonl")) // #nosec G304 -- isolated local audit
	var alert notify.Event
	if err != nil || json.Unmarshal(log, &alert) != nil || alert.Type != notify.FeedGap {
		t.Fatal(err, string(log))
	}
	o = options(t)
	o.Manifests = "../../cmd/gelt-shadow-fleet/manifests"
	if _, err = wiring.Replay(t.Context(), o); err == nil || !strings.Contains(err.Error(), "single-leg") {
		t.Fatal(err)
	}
}

func verifyRejectedTick(t *testing.T, root string, day int, breaker bool) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, "alerts.jsonl")) // #nosec G304 -- isolated local audit
	if err != nil {
		t.Fatal(err)
	}
	trips := 0
	for line := range bytes.Lines(data) {
		var alert notify.Event
		if err = json.Unmarshal(line, &alert); err != nil {
			t.Fatal(err)
		}
		if alert.Type == notify.CircuitBreakerTripped {
			if alert.Severity != notify.SeverityCritical || !strings.Contains(alert.Message, "DAILY_LOSS") {
				t.Fatal(alert)
			}
			trips++
		}
	}
	if breaker && trips != 1 || !breaker && trips != 0 {
		t.Fatalf("breaker=%v, audit=%s", breaker, data)
	}
	db, err := store.OpenFleetStore(filepath.Join(root, "fleet.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	var rows bytes.Buffer
	if err = db.ExportJSONL(t.Context(), &rows); err != nil {
		t.Fatal(err)
	}
	failed := time.Date(2025, time.January, day, 0, 0, 0, 0, time.UTC)
	counts := map[string]int{}
	for line := range bytes.Lines(rows.Bytes()) {
		var row struct {
			Table string
			Bar   time.Time `json:"bar_ts"`
			Last  time.Time `json:"last_bar_ts"`
			At    time.Time `json:"ts_utc"`
		}
		if err = json.Unmarshal(line, &row); err != nil {
			t.Fatal(err)
		}
		if !row.Bar.Before(failed) || !row.Last.Before(failed) || row.At.After(failed) {
			t.Fatalf("failed tick reached SQLite: %s", line)
		}
		counts[row.Table]++
	}
	for _, table := range []string{"market_bars", "equity_points", "lifecycle_receipts"} {
		if counts[table] != 2*(day-1) {
			t.Fatal(counts)
		}
	}
}
