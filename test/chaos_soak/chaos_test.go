//go:build linux

package chaos_soak

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"gelt/internal/lifecycle"
	"gelt/internal/money"
	"gelt/internal/shadowfleet"
	"gelt/internal/wiring"
	"gelt/pkg/notify"
	"gelt/pkg/risk"
)

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

type row struct {
	shadowfleet.Bar
	Provenance, Scenario, Phase string
	Spread                      int64 `json:"spread_bps"`
	Stale                       bool
	Observed                    time.Time `json:"observed_at"`
}

func tape(t *testing.T, scenario, symbol string) []row {
	t.Helper()
	path := filepath.Join(t.TempDir(), "stress.json")
	schema := "shadowfleet"
	if scenario == "stale" {
		schema = "lake"
	}
	cmd := exec.CommandContext(t.Context(), "python3", "-B", "-S", "-E", "-m", "research.stress", "--scenario", scenario, "--symbol", symbol, "--seed", "7", "--schema", schema, "--out", path) // #nosec G204 -- fixed synthetic scenarios
	cmd.Dir = "../.."
	if data, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(data))
	}
	data, err := os.ReadFile(path) // #nosec G304 -- private test output
	check(t, err)
	var rows []row
	if scenario == "stale" {
		// Hourly lake prices are JSON numbers, unlike the daily shadowfleet schema.
		var hourly []struct {
			Symbol, Provenance, Scenario, Phase string
			T                                   time.Time
			Observed                            time.Time `json:"observed_at"`
			Stale                               bool
			C                                   json.Number
		}
		check(t, json.Unmarshal(data, &hourly))
		for _, h := range hourly {
			rows = append(rows, row{Bar: shadowfleet.Bar{Symbol: h.Symbol, T: h.T, C: h.C.String()}, Provenance: h.Provenance, Scenario: h.Scenario, Phase: h.Phase, Stale: h.Stale, Observed: h.Observed})
		}
	} else {
		check(t, json.Unmarshal(data, &rows))
	}
	if len(rows) < 181 && scenario != "stale" || len(rows) < 31 {
		t.Fatalf("short %s tape: %d", scenario, len(rows))
	}
	for _, r := range rows {
		if r.Provenance != "synthetic_stress" || r.Scenario != scenario || r.Symbol != symbol {
			t.Fatal(r)
		}
	}
	return rows
}

type offline struct{ t *testing.T }

func (o offline) RoundTrip(*http.Request) (*http.Response, error) {
	o.t.Error("unexpected outbound HTTP")
	return nil, errors.New("offline")
}

func TestCrash(t *testing.T) {
	original := http.DefaultTransport
	http.DefaultTransport = offline{t}
	t.Cleanup(func() { http.DefaultTransport = original })
	btc, eth := tape(t, "crash", "BTC/USD"), tape(t, "crash", "ETH/USD")
	var paired []row
	// Last five warmup bars include the first executable breakout.
	for i := 175; i <= 180; i++ {
		paired = append(paired, btc[i], eth[i])
	}
	for _, bars := range [][]row{btc, eth} {
		if bars[180].Phase != "event" || money.MustParse(bars[180].O).Mul(money.Int(2)) != money.MustParse(bars[179].C) {
			t.Fatal("overnight shock missing")
		}
	}
	for _, days := range []int{1, 6} {
		dir := t.TempDir()
		path := filepath.Join(t.TempDir(), "paired.json")
		data, err := json.Marshal(paired[:days*2])
		check(t, err)
		check(t, os.WriteFile(path, data, 0600))
		result, err := wiring.Replay(t.Context(), shadowfleet.Options{Mode: "replay", Dir: dir, Manifests: "../shadow_e2e/testdata/manifests", Tape: path})
		root := filepath.Join(dir, "spine")
		if days == 6 {
			if err == nil || !strings.Contains(err.Error(), "TRIP_BREAKER DAILY_LOSS") || result.Console != nil {
				t.Fatalf("crash: %v", err)
			}
			checkSettled(t, root)
		} else {
			check(t, err)
			w := httptest.NewRecorder()
			result.Console.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/state", nil))
			var view struct {
				Fleet     []struct{ Equity money.WireDecimal }
				Lifecycle struct {
					Locked bool `json:"tier3_locked"`
				}
			}
			check(t, json.Unmarshal(w.Body.Bytes(), &view))
			if w.Code != 200 || len(view.Fleet) != 2 || !view.Lifecycle.Locked || regexp.MustCompile(`[0-9]+/[0-9]+`).Match(w.Body.Bytes()) {
				t.Fatal(w.Body.String())
			}
			for _, card := range view.Fleet {
				if card.Equity.String() != "10000.00" {
					t.Fatal(card)
				}
			}
		}

	}
}

func checkSettled(t *testing.T, root string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, "lifecycle", "snapshot.json")) // #nosec G304 -- local synthetic run
	check(t, err)
	var snap lifecycle.Snapshot
	check(t, json.Unmarshal(data, &snap))
	if !snap.Locked || len(snap.Recent) != 10 || snap.Mode != "replay" {
		t.Fatal(snap)
	}
	audit, err := os.ReadFile(filepath.Join(root, "alerts.jsonl")) // #nosec G304 -- local synthetic run
	check(t, err)
	trips, digests := 0, 0
	for line := range bytes.Lines(audit) {
		var event notify.Event
		check(t, json.Unmarshal(line, &event))
		switch event.Type {
		case notify.CircuitBreakerTripped:
			if event.Severity != notify.SeverityCritical || !strings.Contains(event.Message, "DAILY_LOSS") {
				t.Fatal(event)
			}
			trips++
		case notify.DailyDigest:
			if notify.Redact(event.Message) != event.Message || !strings.Contains(event.Message, "T00:00:00Z") {
				t.Fatal(event)
			}
			digests++
		case notify.StrategyQualified, notify.StrategyRejected, notify.StrategyPromoted, notify.StrategyDemoted, notify.FeedGap, notify.DaemonHealth:
			t.Fatal(event)
		default:
			t.Fatal(event)
		}
	}
	if digests != 5 || trips != 1 {
		t.Fatal(string(audit))
	}
	db := open(t, filepath.Join(root, "fleet.db"))
	for _, id := range []string{"btc-short-window", "eth-short-window"} {
		b, err := db.Book(t.Context(), id)
		check(t, err)
		if b.Qty.Sign() <= 0 || b.Cash.Add(b.Basis) != money.Int(10000).Add(b.RealizedPnL) || b.LastBar.Format(time.DateOnly) != "2020-06-28" {
			t.Fatal(b)
		}
	}
	counted(t, db, 2, 10)
}

func TestStaleAndFloor(t *testing.T) {
	rows := tape(t, "stale", "BTC/USD")
	one, floor, unit := money.Int(1), money.MustParse("0.000207247"), money.MustParse("0.000000001")
	g, err := risk.NewGovernor(risk.GovernorPolicy{MaxGrossExposure: one, MaxAssetWeight: one, MaxClusterWeight: one, MaxDailyLossBPS: money.Int(500), MaxRollingDrawdownBPS: money.Int(1500), CooldownBars: 2, MaxSnapshotAgeSeconds: 300, OwnerBTCFloor: floor})
	check(t, err)
	test := func(r row, qty money.Decimal, reason string) {
		p := money.MustParse(r.C)
		held := floor.Add(unit)
		eq := one.Add(held.Mul(p))
		s := risk.GovernorSnapshot{Bar: 1, AsOf: r.Observed, Equity: eq, DayOpenEquity: eq, RollingPeakEquity: eq, Cash: one, Positions: map[string]risk.SpotMark{r.Symbol: {Qty: held, Price: p}}}
		d := g.PreTrade(r.T, s, risk.SpotProposal{Symbol: r.Symbol, Side: "SELL", Qty: qty})
		if reason == "" {
			if d.Action != risk.Allow || held.Sub(d.ApprovedQty) != floor {
				t.Fatal(d)
			}
		} else if d.Action != risk.Block || !d.ApprovedQty.IsZero() || len(d.ReasonCodes) != 1 || d.ReasonCodes[0] != reason {
			t.Fatal(d)
		}
	}
	test(rows[23], unit.Add(unit), "OWNER_BTC_FLOOR_PROTECTED")
	for i, r := range rows[24:30] {
		if !r.Stale || r.Phase != "event" || !r.Observed.Equal(rows[23].T) || r.T.Sub(r.Observed) != time.Duration(i+1)*time.Hour {
			t.Fatal(r)
		}
		test(r, unit, "STALE_EQUITY_SNAPSHOT")
	}
	test(rows[30], unit, "")
}

func TestWire(t *testing.T) {
	w, err := money.NewWireDecimal(money.Int(50).Quo(money.Int(3)), 2)
	check(t, err)
	b, err := json.Marshal(w)
	check(t, err)
	if string(b) != `"16.67"` || json.Unmarshal([]byte(`"50/3"`), &w) == nil || notify.Redact("api_key=synthetic") != "[redacted]" {
		t.Fatal(string(b))
	}
}
