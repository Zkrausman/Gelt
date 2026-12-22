package server

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"time"

	"gelt/internal/money"
	"gelt/pkg/broker"
	"gelt/pkg/config"
	"gelt/pkg/data"
	"gelt/pkg/health"
	"gelt/pkg/plans"
	"gelt/pkg/regime"
	"gelt/pkg/risk"
	"gelt/pkg/robinhood"
	"gelt/pkg/shadow"
	"gelt/pkg/store"
)

// TelemetryServer provides system state via REST endpoints
type TelemetryServer struct {
	activePlanEngine *plans.PlanRegistry
	featureRegistry  *data.FeatureRegistry
	address          string
	mux              *http.ServeMux
	store            *store.Store
	metricSymbol     string
}

// NewTelemetryServer initializes a new TelemetryServer
func NewTelemetryServer(address string, activeEngine *plans.PlanRegistry, featureRegistry *data.FeatureRegistry) *TelemetryServer {
	if featureRegistry == nil {
		featureRegistry = data.NewFeatureRegistry()
	}

	dbPath := os.Getenv("DB_PATH")
	if dbPath == "" {
		dbPath = "gelt_journal.db"
	}
	sStore, err := store.NewStore(dbPath)
	if err != nil {
		fmt.Printf("Warning: Failed to initialize store for TelemetryServer: %v\n", err)
	}

	sym := ""
	if appCfg, err := config.LoadAppConfig(); err == nil && len(appCfg.WatchSymbols) > 0 {
		sym = appCfg.WatchSymbols[0]
	}

	s := &TelemetryServer{
		address:          address,
		mux:              http.NewServeMux(),
		activePlanEngine: activeEngine,
		featureRegistry:  featureRegistry,
		store:            sStore,
		metricSymbol:     sym,
	}
	s.setupRoutes()
	return s
}
func (s *TelemetryServer) setupRoutes() {
	s.mux.HandleFunc("/replay", replayViewer(os.Getenv("GELT_REPLAY_FILE"), os.Getenv("GELT_LEADERBOARD_FILE")))
	s.mux.HandleFunc("/api/v1/health", s.handleHealth)
	s.mux.HandleFunc("/api/v1/regime", s.handleRegime)
	s.mux.HandleFunc("/api/v1/risk", s.handleRisk)
	s.mux.HandleFunc("/api/v1/shadow", s.handleShadow)
	s.mux.HandleFunc("/api/v1/metrics", s.handleMetrics)
	s.mux.HandleFunc("/api/v1/features", s.handleFeatures)
	s.mux.HandleFunc("/api/v1/features/query", s.handleFeatureQuery)
	s.mux.HandleFunc("/api/v1/strategies/dynamic", s.handleDynamicStrategies)
	s.mux.HandleFunc("/api/v1/strategies/dynamic/", s.handleDynamicStrategies)

	// Serve static files
	s.serveStaticFiles()
}

// Start runs the server and blocks.
func (s *TelemetryServer) Start() error {
	server := &http.Server{
		Addr:    s.address,
		Handler: s.mux,
	}
	fmt.Printf("Starting Gelt Telemetry Server on http://%s\n", s.address)
	return server.ListenAndServe()
}

// StartAsync runs the server in a goroutine.
func (s *TelemetryServer) StartAsync() {
	go func() {
		if err := s.Start(); err != nil && err != http.ErrServerClosed {
			fmt.Printf("Telemetry Server Error: %v\n", err)
		}
	}()
}

func (s *TelemetryServer) handleHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	home, _ := os.UserHomeDir()
	cfg, err := robinhood.LoadConfig(fmt.Sprintf("%s/.gelt/gelt_mcp.json", home))
	var status health.HealthReport
	if err == nil {
		status = health.RunPreMarketCheck(cfg)
	} else {
		status = health.HealthReport{
			MCPReachable:  false,
			OAuthValid:    false,
			AccountHealth: false,
			LatencyMs:     0,
			Checks: []health.CheckResult{
				{Name: "MCP Server Pulse", Status: "FAIL", Latency: 0, Message: "Config missing"},
				{Name: "OAuth State", Status: "FAIL", Latency: 0, Message: "Config missing"},
				{Name: "Account Health", Status: "FAIL", Latency: 0, Message: "Config missing"},
			},
		}
	}

	if err := json.NewEncoder(w).Encode(status); err != nil {
		slog.Warn("failed to encode health response", "error", err)
	}
}

func (s *TelemetryServer) handleRegime(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	closePrices := []float64{150, 151, 152, 149, 148, 145, 140, 138, 135, 133, 130, 132, 131, 134, 135, 137, 139, 141, 143, 145, 147}

	reg, _ := regime.EvaluateRegime(18.5, closePrices)

	planReg := plans.DefaultPlanSuite()
	planNames := planReg.List()

	resp := map[string]interface{}{
		"vix":                reg.VIXValue,
		"ema20_slope":        reg.EMA20Slope,
		"is_volatile":        reg.AlertTriggered,
		"recommended_action": reg.RecommendedPlan,
		"active_plan":        "options-alpha",
		"available_plans":    planNames,
	}

	if err := json.NewEncoder(w).Encode(resp); err != nil {
		slog.Warn("failed to encode regime response", "error", err)
	}
}

func (s *TelemetryServer) handleRisk(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	appCfg, _ := config.LoadAppConfig()
	gov := risk.DefaultRiskLimits(appCfg)

	// RiskLimits is a legacy float configuration. Convert only for display.
	dailyCap, err := money.ParseWireDecimal(strconv.FormatFloat(gov.DailyLossCapUsd, 'f', 2, 64))
	if err != nil {
		http.Error(w, "Invalid risk data", http.StatusInternalServerError)
		return
	}
	resp := map[string]interface{}{
		"daily_cap":         dailyCap,
		"current_drawdown":  0.0,
		"max_position_size": gov.MaxPositionPct,
		"active_positions":  []map[string]interface{}{},
	}

	home, _ := os.UserHomeDir()
	cfg, err := robinhood.LoadConfig(fmt.Sprintf("%s/.gelt/gelt_mcp.json", home))
	if err == nil {
		telemetry, err := broker.GetAccountTelemetry(cfg)
		if err == nil && telemetry != nil {
			stop, err := money.NewWireDecimal(money.Int(0), 2)
			if err != nil {
				http.Error(w, "Invalid risk data", http.StatusInternalServerError)
				return
			}
			positions := make([]map[string]interface{}, 0, len(telemetry.Positions))
			for _, p := range telemetry.Positions {
				qty, err := money.NewWireDecimal(p.Quantity, 9)
				if err != nil {
					http.Error(w, "Invalid risk data", http.StatusInternalServerError)
					return
				}
				pnl, err := money.NewWireDecimal(p.UnrealizedPnL, 2)
				if err != nil {
					http.Error(w, "Invalid risk data", http.StatusInternalServerError)
					return
				}
				positions = append(positions, map[string]interface{}{
					"symbol":         p.Symbol,
					"qty":            qty,
					"unrealized_pnl": pnl,
					"atr_stop":       stop,
				})
			}
			resp["active_positions"] = positions
		} else {
			fmt.Printf("Warning: Failed to fetch live account telemetry: %v\n", err)
		}
	}

	if err := json.NewEncoder(w).Encode(resp); err != nil {
		slog.Warn("failed to encode risk response", "error", err)
	}
}

func (s *TelemetryServer) handleShadow(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	store := shadow.DefaultStore()
	perf, _ := store.GetPerformance("options-alpha")
	if len(perf) == 0 {
		perf = append(perf, shadow.PlanPerformance{
			PlanName:    "options-alpha",
			IsLive:      true,
			TotalTrades: 0,
		})
	}

	if err := json.NewEncoder(w).Encode(perf); err != nil {
		slog.Warn("failed to encode shadow response", "error", err)
	}
}

func (s *TelemetryServer) handleFeatures(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "Only GET and HEAD are supported.", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if s.featureRegistry == nil {
		s.featureRegistry = data.NewFeatureRegistry()
	}

	key := r.URL.Query().Get("key")
	if key != "" {
		s.handleFeatureQuery(w, r)
		return
	}

	streams := s.featureRegistry.ListFeatures()
	prefixes := s.featureRegistry.ListRegisteredPrefixes()

	resp := map[string]interface{}{
		"available_prefixes": prefixes,
		"streams":            streams,
	}

	if err := json.NewEncoder(w).Encode(resp); err != nil {
		slog.Warn("failed to encode feature-list response", "error", err)
	}
}

func (s *TelemetryServer) handleFeatureQuery(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "Only GET and HEAD are supported.", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if s.featureRegistry == nil {
		s.featureRegistry = data.NewFeatureRegistry()
	}

	key := r.URL.Query().Get("key")
	if key == "" {
		if s.metricSymbol == "" {
			w.WriteHeader(http.StatusBadRequest)
			if err := json.NewEncoder(w).Encode(map[string]string{
				"status":  "CONFIG_INVALID",
				"message": "No feature key provided and no default watch symbols configured",
			}); err != nil {
				slog.Warn("failed to encode invalid feature-query response", "error", err)
			}
			return
		}
		key = "Equity." + s.metricSymbol
	}

	daysStr := r.URL.Query().Get("days")
	days := 30
	if val, err := strconv.Atoi(daysStr); err == nil && val > 0 {
		days = val
	}

	startStr := r.URL.Query().Get("start")
	endStr := r.URL.Query().Get("end")

	end := time.Now()
	start := end.AddDate(0, 0, -days)

	if startStr != "" {
		if t, err := time.Parse(time.RFC3339, startStr); err == nil {
			start = t
		}
	}
	if endStr != "" {
		if t, err := time.Parse(time.RFC3339, endStr); err == nil {
			end = t
		}
	}

	req := data.FeatureRequest{
		FeatureKey: key,
		Start:      start,
		End:        end,
		Resolution: 24 * time.Hour,
	}

	pts, err := s.featureRegistry.Query(r.Context(), req)
	if err != nil {
		http.Error(w, fmt.Sprintf(`{"error": "%s"}`, err.Error()), http.StatusInternalServerError)
		return
	}

	resp := map[string]interface{}{
		"key":    key,
		"days":   days,
		"points": pts,
	}

	if err := json.NewEncoder(w).Encode(resp); err != nil {
		slog.Warn("failed to encode feature-query response", "error", err)
	}
}

// Close terminates the telemetry server connections and closes the underlying store.
func (s *TelemetryServer) Close() error {
	if s.store != nil {
		return s.store.Close()
	}
	return nil
}
