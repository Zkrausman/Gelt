package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gelt/pkg/data"
)

const edgeFleet = `{
 "schema":"gelt.synthetic.replay.v1","source":{"mode":"replay"},
 "fleet":[{"strategy_id":"sample","mode":"replay","bars":0,"freshness":"current",
 "equity":"50/3","drawdown":"1/100000000",
 "legs":[{"symbol":"BTC/USD","cash":"9007199254740993.01","qty":"0.000000001","realized":"0"}]}]
}`

func TestEdgeConsolePaths(t *testing.T) {
	h := NewCobaltConsole(CobaltFiles{Fleet: terminalFixture(t, edgeFleet)})
	for _, path := range []string{"/api/unknown", "/strategies/", "/strategies/absent", "/strategies/sample/summary"} {
		t.Run(path, func(t *testing.T) {
			if got := opsRequest(t, h, http.MethodGet, path, http.StatusNotFound); got != "404 page not found\n" {
				t.Fatalf("unexpected error body %q", got)
			}
		})
	}
}

func TestEdgeReadOnlyMethods(t *testing.T) {
	console := NewCobaltConsole(CobaltFiles{})
	for _, route := range []struct {
		path    string
		handler http.Handler
	}{
		{"/api/state", console}, {"/strategies/sample", console}, {"/replay", replayViewer("", "")},
	} {
		for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete} {
			t.Run(method+route.path, func(t *testing.T) {
				w := httptest.NewRecorder()
				route.handler.ServeHTTP(w, httptest.NewRequest(method, route.path, nil))
				if w.Code != http.StatusMethodNotAllowed || w.Header().Get("Allow") != "GET" || w.Body.String() != "Only GET is supported.\n" {
					t.Fatalf("status=%d allow=%q body=%q", w.Code, w.Header().Get("Allow"), w.Body.String())
				}
			})
		}
	}
}

func TestEdgeConfiguredReports(t *testing.T) {
	// The handler only receives a temporary fixture selected at construction.
	for _, tc := range []struct {
		name, body string
		status     int
		message    string
	}{
		{"malformed", "fixture report", http.StatusUnprocessableEntity, "Invalid replay export.\n"},
		{"over limit", strings.Repeat(" ", replayLimit+1), http.StatusRequestEntityTooLarge, "Replay export exceeds 4 MiB.\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := replayViewer(terminalFixture(t, tc.body), "")
			if got := opsRequest(t, h, http.MethodGet, "/replay?path=sample", tc.status); got != tc.message {
				t.Fatalf("unexpected error body %q", got)
			}
		})
	}
}

func TestEdgeFeatureQueries(t *testing.T) {
	registry := data.NewFeatureRegistry()
	registry.Register("Fixture", &mockProvider{points: []data.DataPoint{{Timestamp: time.Unix(0, 0).UTC(), Value: 7}}})
	s := &TelemetryServer{mux: http.NewServeMux(), featureRegistry: registry}
	s.setupRoutes()
	const path = "/api/v1/features/query?"
	t.Run("no configured symbol", func(t *testing.T) {
		body := opsRequest(t, s.mux, http.MethodGet, path+"symbol=invalid&limit=none", http.StatusBadRequest)
		var out map[string]string
		if err := json.Unmarshal([]byte(body), &out); err != nil || len(out) != 2 || out["status"] != "CONFIG_INVALID" || out["message"] != "No feature key provided and no default watch symbols configured" {
			t.Fatalf("unexpected configuration response %q", body)
		}
	})
	for _, tc := range []struct {
		name, query string
		days        int
	}{
		{"oversized", "days=" + strings.Repeat("9", 512), 30},
		{"non numeric", "days=many", 30},
		{"non positive", "days=-1", 30},
		{"unused filters", "days=2&symbol=invalid&limit=-1", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := opsRequest(t, s.mux, http.MethodGet, path+"key=Fixture&"+tc.query, http.StatusOK)
			var out struct {
				Key    string
				Days   int
				Points []data.DataPoint
			}
			if err := json.Unmarshal([]byte(body), &out); err != nil || out.Key != "Fixture" || out.Days != tc.days || len(out.Points) != 1 || out.Points[0].Value != 7 {
				t.Fatalf("unexpected query response %q", body)
			}
		})
	}
}

func TestEdgeStateDecimals(t *testing.T) {
	h := NewCobaltConsole(CobaltFiles{Fleet: terminalFixture(t, edgeFleet)})
	body := opsRequest(t, h, http.MethodGet, "/api/state?symbol=invalid&limit=none", http.StatusOK)
	var out struct {
		Fleet []struct {
			ID, Equity, Drawdown string
			Legs                 []struct{ Cash, Qty, Realized string }
		}
		Lifecycle json.RawMessage
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Fleet) != 1 || len(out.Fleet[0].Legs) != 1 || string(out.Lifecycle) != "null" {
		t.Fatalf("unexpected state %s", body)
	}
	card := out.Fleet[0]
	leg := card.Legs[0]
	if card.ID != "sample" || card.Equity != "16.67" || card.Drawdown != "0.00000001" || leg.Cash != "9007199254740993.01" || leg.Qty != "0.000000001" || leg.Realized != "0.00" {
		t.Fatalf("unexpected decimal projection %+v", card)
	}
}

func TestEdgeFeatureMethods(t *testing.T) {
	for _, route := range []struct{ name, path string }{
		{"list", "/api/v1/features"},
		{"keyed list", "/api/v1/features?key=Fixture"},
		{"query", "/api/v1/features/query?key=Fixture"},
	} {
		t.Run(route.name, func(t *testing.T) {
			s := &TelemetryServer{mux: http.NewServeMux()}
			s.setupRoutes()
			for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch, http.MethodOptions} {
				t.Run(method, func(t *testing.T) {
					w := httptest.NewRecorder()
					s.mux.ServeHTTP(w, httptest.NewRequest(method, route.path, nil))
					if w.Code != http.StatusMethodNotAllowed || w.Header().Get("Allow") != "GET, HEAD" || w.Body.String() != "Only GET and HEAD are supported.\n" {
						t.Fatalf("status=%d allow=%q body=%q", w.Code, w.Header().Get("Allow"), w.Body.String())
					}
					if s.featureRegistry != nil {
						t.Fatal("rejected method initialized registry")
					}
				})
			}
			s.featureRegistry = data.NewFeatureRegistry()
			s.featureRegistry.Register("Fixture", &mockProvider{points: []data.DataPoint{{Timestamp: time.Unix(0, 0).UTC(), Value: 7}}})
			for _, method := range []string{http.MethodGet, http.MethodHead} {
				t.Run(method, func(t *testing.T) {
					w := httptest.NewRecorder()
					s.mux.ServeHTTP(w, httptest.NewRequest(method, route.path, nil))
					if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "application/json" {
						t.Fatalf("status=%d headers=%v", w.Code, w.Header())
					}
					// ResponseRecorder does not apply net/http's HEAD body suppression.
					if method == http.MethodHead {
						return
					}
					var out struct {
						Streams []data.FeatureStream
						Key     string
						Points  []data.DataPoint
					}
					if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
						t.Fatal(err)
					}
					if route.path == "/api/v1/features" {
						if len(out.Streams) == 0 {
							t.Fatal("empty feature list")
						}
					} else if out.Key != "Fixture" || len(out.Points) != 1 || out.Points[0].Value != 7 {
						t.Fatalf("unexpected query result %+v", out)
					}
				})
			}
		})
	}
}
