package robinhood

import (
	crand "crypto/rand"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestSaveAndLoadConfig(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "mcp.json")

	originalCfg := MCPConfig{
		ServerURL: "https://mcp.robinhood.com/v1/agentic/test-user",
		AccountID: "AGENTIC_123456",
	}

	if err := SaveConfig(configPath, originalCfg); err != nil {
		t.Fatalf("SaveConfig failed: %v", err)
	}

	loadedCfg, err := LoadConfig(configPath)
	if err != nil {
		t.Fatalf("LoadConfig failed: %v", err)
	}

	if loadedCfg.ServerURL != originalCfg.ServerURL {
		t.Errorf("expected ServerURL %s, got %s", originalCfg.ServerURL, loadedCfg.ServerURL)
	}

	info, err := os.Stat(configPath)
	if err != nil {
		t.Fatalf("os.Stat failed: %v", err)
	}

	if runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Errorf("expected permissions 0600, got %04o", info.Mode().Perm())
	}
}

func TestGetLatestRTHOpen(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatalf("failed to load timezone: %v", err)
	}

	tests := []struct {
		name     string
		now      time.Time
		expected time.Time
	}{
		{
			name:     "Tuesday during RTH",
			now:      time.Date(2023, 10, 10, 14, 0, 0, 0, loc), // Tuesday 2:00 PM ET
			expected: time.Date(2023, 10, 10, 9, 30, 0, 0, loc).UTC(),
		},
		{
			name:     "Tuesday before RTH",
			now:      time.Date(2023, 10, 10, 8, 0, 0, 0, loc),       // Tuesday 8:00 AM ET
			expected: time.Date(2023, 10, 9, 9, 30, 0, 0, loc).UTC(), // Monday 9:30 AM ET
		},
		{
			name:     "Monday before RTH",
			now:      time.Date(2023, 10, 9, 8, 0, 0, 0, loc),        // Monday 8:00 AM ET
			expected: time.Date(2023, 10, 6, 9, 30, 0, 0, loc).UTC(), // Friday 9:30 AM ET
		},
		{
			name:     "Saturday",
			now:      time.Date(2023, 10, 7, 12, 0, 0, 0, loc),       // Saturday 12:00 PM ET
			expected: time.Date(2023, 10, 6, 9, 30, 0, 0, loc).UTC(), // Friday 9:30 AM ET
		},
		{
			name:     "Sunday",
			now:      time.Date(2023, 10, 8, 12, 0, 0, 0, loc),       // Sunday 12:00 PM ET
			expected: time.Date(2023, 10, 6, 9, 30, 0, 0, loc).UTC(), // Friday 9:30 AM ET
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := getLatestRTHOpen(tt.now)
			if !got.Equal(tt.expected) {
				t.Errorf("getLatestRTHOpen() = %v, want %v", got, tt.expected)
			}
		})
	}
}

func TestResolveMCPTimeout(t *testing.T) {
	tests := []struct {
		name       string
		cfgTimeout int
		expected   int
		expectErr  bool
	}{
		{"Configured to 30", 30, 30, false},
		{"Configured to 0 (default)", 0, 15, false},
		{"Configured to -1 (error)", -1, 0, true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := resolveMCPTimeout(tc.cfgTimeout)
			if tc.expectErr {
				if err == nil {
					t.Errorf("expected error, got nil")
				}
			} else {
				if err != nil {
					t.Errorf("unexpected error: %v", err)
				}
				if got != tc.expected {
					t.Errorf("expected %d, got %d", tc.expected, got)
				}
			}
		})
	}
}

func TestGenerateOAuthState(t *testing.T) {
	state1, err := generateOAuthState()
	if err != nil {
		t.Fatalf("generateOAuthState() failed: %v", err)
	}

	state2, err := generateOAuthState()
	if err != nil {
		t.Fatalf("generateOAuthState() failed on second call: %v", err)
	}

	if state1 == state2 {
		t.Errorf("generateOAuthState() returned predictable state: %s", state1)
	}

	if len(state1) < 22 {
		// 16 bytes base64 encoded is 22 chars without padding, 24 with.
		t.Errorf("generateOAuthState() returned state that is too short (expected at least 22 chars): %d", len(state1))
	}

	if strings.Contains(state1, "=") || strings.Contains(state1, "+") || strings.Contains(state1, "/") {
		t.Errorf("generateOAuthState() contains non-URL-safe characters: %s", state1)
	}
}

func TestOAuthCallbackHandler_StateMismatch(t *testing.T) {
	expectedState := "secure-state"
	codeChan := make(chan string, 1)
	errChan := make(chan error, 1)

	handler := OAuthCallbackHandler(expectedState, codeChan, errChan)

	req, _ := http.NewRequest("GET", "/callback?code=fake-code&state=bad-state", nil)
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusBadRequest {
		t.Errorf("expected HTTP 400 Bad Request, got %d", rr.Code)
	}

	select {
	case err := <-errChan:
		if !strings.Contains(err.Error(), "OAuth state mismatch") {
			t.Errorf("expected state mismatch error, got: %v", err)
		}
	default:
		t.Errorf("expected error in errChan, got none")
	}

	select {
	case <-codeChan:
		t.Errorf("expected no code in codeChan, got one")
	default:
	}
}

func TestOAuthCallbackHandler_StateMatch(t *testing.T) {
	expectedState := "secure-state-match"
	codeChan := make(chan string, 1)
	errChan := make(chan error, 1)

	handler := OAuthCallbackHandler(expectedState, codeChan, errChan)

	req, _ := http.NewRequest("GET", "/callback?code=valid-auth-code&state=secure-state-match", nil)
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Errorf("expected HTTP 200 OK, got %d", rr.Code)
	}

	select {
	case code := <-codeChan:
		if code != "valid-auth-code" {
			t.Errorf("expected valid-auth-code, got: %s", code)
		}
	default:
		t.Errorf("expected code in codeChan, got none")
	}

	select {
	case err := <-errChan:
		t.Errorf("expected no error in errChan, got: %v", err)
	default:
	}
}

func TestAuthenticateInteractive_ConfigErrors(t *testing.T) {
	tempDir := t.TempDir()
	t.Setenv("USERPROFILE", tempDir)
	t.Setenv("HOME", tempDir)

	// 2. Malformed Config: Should abort immediately with a config parsing error
	// before it ever tries to open a browser or block.
	cfgPath := filepath.Join(tempDir, ".gelt", "config.json")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0755); err != nil {
		t.Fatalf("failed to create config dir: %v", err)
	}
	if err := os.WriteFile(cfgPath, []byte("NOT VALID JSON"), 0644); err != nil {
		t.Fatalf("failed to write malformed config: %v", err)
	}

	err := AuthenticateInteractive(tempDir)
	if err == nil {
		t.Fatalf("expected error for malformed config, got nil")
	}
	if !strings.Contains(err.Error(), "failed to load configuration") {
		t.Errorf("expected load configuration error, got: %v", err)
	}
}

type tier3LockedPanicEntropyReader struct{}

func (tier3LockedPanicEntropyReader) Read([]byte) (int, error) {
	panic("Tier 3 locked order path read entropy")
}

func requireTier3Locked(t *testing.T, result *OrderResult, err error) {
	t.Helper()
	if result != nil {
		t.Fatalf("locked order path returned a result: %#v", result)
	}
	if !errors.Is(err, ErrTier3Locked) || err.Error() != "tier3_locked" {
		t.Fatalf("locked order path error = %v, want ErrTier3Locked", err)
	}
}

func TestTier3LockedDispatch(t *testing.T) {
	originalEntropyReader := crand.Reader
	crand.Reader = tier3LockedPanicEntropyReader{}
	t.Cleanup(func() { crand.Reader = originalEntropyReader })

	t.Run("T02_nil_config", func(t *testing.T) {
		result, err := ExecuteMCPOrder(nil, "SYNTHETIC", 1, 10, "buy")
		requireTier3Locked(t, result, err)
		result, err = executeMCPOrderInternal(nil, "SYNTHETIC", 1, 10, "sell", tier3LockedPanicEntropyReader{})
		requireTier3Locked(t, result, err)
	})

	t.Run("T02_fake_config_entropy_and_network_spies", func(t *testing.T) {
		var networkAttempts atomic.Int64
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			networkAttempts.Add(1)
			w.WriteHeader(http.StatusBadGateway)
		}))
		defer server.Close()

		cfg := &MCPConfig{ServerURL: server.URL, AccountID: "synthetic-account", AuthToken: "synthetic-token", IsSandbox: false}
		result, err := ExecuteMCPOrder(cfg, "SYNTHETIC", 1, 10, "buy")
		requireTier3Locked(t, result, err)
		result, err = executeMCPOrderInternal(cfg, "SYNTHETIC", 1, 10, "sell", tier3LockedPanicEntropyReader{})
		requireTier3Locked(t, result, err)
		if got := networkAttempts.Load(); got != 0 {
			t.Fatalf("locked order path attempted %d fake network requests", got)
		}
	})
}

func TestTier3LockedConcurrent(t *testing.T) {
	t.Run("T03_50_parallel_calls", func(t *testing.T) {
		t.Setenv("GELT_TIER3_UNLOCK", "1")
		t.Setenv("GELT_ENABLE_LIVE_ORDERS", "true")
		t.Setenv("ROBINHOOD_MCP_ALLOW_ORDERS", "true")
		t.Setenv("ROBINHOOD_MCP_SANDBOX", "false")

		var networkAttempts atomic.Int64
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			networkAttempts.Add(1)
			w.WriteHeader(http.StatusBadGateway)
		}))
		defer server.Close()

		type callResult struct {
			result *OrderResult
			err    error
		}
		const calls = 50
		results := make(chan callResult, calls)
		var group sync.WaitGroup
		for i := 0; i < calls; i++ {
			i := i
			group.Add(1)
			go func() {
				defer group.Done()
				side := "buy"
				if i%2 == 1 {
					side = "sell"
				}
				cfg := &MCPConfig{ServerURL: server.URL, AccountID: "synthetic-account", AuthToken: "synthetic-token", IsSandbox: i%3 == 0}
				if i%2 == 0 {
					result, err := ExecuteMCPOrder(cfg, "SYNTHETIC", 1, 10, side)
					results <- callResult{result: result, err: err}
					return
				}
				result, err := executeMCPOrderInternal(cfg, "SYNTHETIC", 1, 10, side, tier3LockedPanicEntropyReader{})
				results <- callResult{result: result, err: err}
			}()
		}
		group.Wait()
		close(results)
		completed := 0
		for result := range results {
			completed++
			if result.result != nil || !errors.Is(result.err, ErrTier3Locked) {
				t.Errorf("concurrent call returned result=%#v err=%v", result.result, result.err)
			}
		}
		if completed != calls {
			t.Fatalf("completed %d denials, want %d", completed, calls)
		}
		if got := networkAttempts.Load(); got != 0 {
			t.Fatalf("concurrent locked path attempted %d fake network requests", got)
		}
	})
}
