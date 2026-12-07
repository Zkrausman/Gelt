package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gelt/pkg/broker"
)

const mockOptionsEnv = "# synthetic only\nAPCA_API_BASE_URL=https://paper-api.alpaca.markets/v2/\nAPCA_API_KEY_ID=synthetic-key\nAPCA_API_SECRET_KEY=synthetic-secret\n"

func TestOptionsChainLookupPaperEnv(t *testing.T) {
	got, err := parseOptionsPaperEnv(mockOptionsEnv + "OTHER=unrelated-canary\n")
	if err != nil || got != (optionsPaperConfig{"https://paper-api.alpaca.markets", "synthetic-key", "synthetic-secret"}) {
		t.Fatal("synthetic paper configuration did not parse")
	}
	for _, raw := range []string{
		"", strings.Replace(mockOptionsEnv, "paper-api", "api", 1),
		strings.Replace(mockOptionsEnv, "synthetic-key", "", 1),
		strings.Replace(mockOptionsEnv, "synthetic-key", "\"quoted\"", 1),
		strings.Replace(mockOptionsEnv, "synthetic-secret", "$(private-canary)", 1),
		strings.Replace(mockOptionsEnv, "synthetic-secret", "secret with space", 1),
		strings.Replace(mockOptionsEnv, "synthetic-key", strings.Repeat("x", 257), 1),
		mockOptionsEnv + "APCA_API_KEY_ID=private-canary\n", strings.Repeat("x", optionsPaperEnvMaxBytes+1),
	} {
		if value, err := parseOptionsPaperEnv(raw); value != (optionsPaperConfig{}) || err != errOptionsPaperEnv {
			t.Fatal("invalid configuration was not rejected with a fixed error")
		}
	}
}

func TestOptionsChainLookupPrivateFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".env")
	if err := os.WriteFile(path, []byte(mockOptionsEnv), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadOptionsPaperEnv(path); err != nil {
		t.Fatal("private synthetic file rejected")
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := loadOptionsPaperEnv(path); err == nil {
		t.Fatal("nonprivate credential file accepted")
	}
	if err := os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(path, link); err == nil {
		if _, err := loadOptionsPaperEnv(link); err == nil {
			t.Fatal("credential symlink accepted")
		}
	}
	if _, err := loadOptionsPaperEnv(filepath.Join(dir, "missing")); err == nil {
		t.Fatal("missing file accepted")
	}
}

func TestOptionsChainLookupDispatch(t *testing.T) {
	args := []string{"DEMO", "2026-08-21", "indicative"}
	credentials, _ := parseOptionsPaperEnv(mockOptionsEnv)
	for _, tc := range []struct {
		name             string
		args             []string
		loadErr, readErr error
		empty            bool
		want             string
		loads, reads     int
	}{
		{"success", args, nil, nil, false, "", 1, 1},
		{"no operands", nil, nil, nil, false, "invalid_arguments", 0, 0},
		{"invalid root", []string{"DEMO/PRIVATE", args[1], args[2]}, nil, nil, false, "invalid_arguments", 0, 0},
		{"invalid date", []string{args[0], "2026-02-29", args[2]}, nil, nil, false, "invalid_arguments", 0, 0},
		{"invalid feed", []string{args[0], args[1], "automatic"}, nil, nil, false, "invalid_arguments", 0, 0},
		{"configuration", args, errors.New("private-canary"), nil, false, "invalid_configuration", 1, 0},
		{"reader config", args, nil, broker.ErrOptionsReadConfig, false, "invalid_configuration", 1, 1},
		{"response", args, nil, broker.ErrOptionsReadResponse, false, "invalid_response", 1, 1},
		{"page limit", args, nil, broker.ErrOptionsReadPageLimit, false, "page_limit", 1, 1},
		{"transport", args, nil, errors.New("private-canary"), false, "read_unavailable", 1, 1},
		{"empty success", args, nil, nil, true, "invalid_response", 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out, diagnostic bytes.Buffer
			loads, reads := 0, 0
			ctx := context.Background()
			code := runOptionsChainLookup(ctx, tc.args, &out, &diagnostic, func() (optionsPaperConfig, error) { loads++; return credentials, tc.loadErr }, func(got context.Context, c optionsPaperConfig, root, date, feed string, filters broker.OptionsChainFilters) (broker.OptionsReadReport, error) {
				reads++
				if got != ctx || c != credentials || root != args[0] || date != args[1] || feed != args[2] || filters.MaxPages != 20 {
					t.Fatal("unexpected selection or configuration")
				}
				if tc.empty {
					return broker.OptionsReadReport{}, nil
				}
				return broker.OptionsReadReport{Text: "synthetic bounded report\n"}, tc.readErr
			})
			if loads != tc.loads || reads != tc.reads {
				t.Fatalf("loads=%d reads=%d", loads, reads)
			}
			if tc.want == "" {
				if code != 0 || diagnostic.Len() != 0 || !strings.Contains(out.String(), "EXPLICIT READ-ONLY MARKET-DATA LOOKUP") || !strings.HasSuffix(out.String(), "synthetic bounded report\n") {
					t.Fatal("wrong success presentation")
				}
			} else if code != 1 || out.Len() != 0 || diagnostic.String() != "options-chain: "+tc.want+"\n" {
				t.Fatal("wrong sanitized failure")
			}
		})
	}
}

func TestOptionsChainOfflineDispatchIgnoresEnv(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.WriteFile(".env", []byte("APCA_API_BASE_URL=invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("fixture.json", []byte(`{"snapshots":{},"next_page_token":null}`), 0600); err != nil {
		t.Fatal(err)
	}
	var out, diagnostic bytes.Buffer
	if code := runOptionsChain([]string{"DEMO", "2026-08-21", "indicative", "fixture.json"}, &out, &diagnostic); code != 0 || diagnostic.Len() != 0 || !strings.Contains(out.String(), "OFFLINE FIXTURE ONLY") {
		t.Fatal("offline mode affected by credential file")
	}
	out.Reset()
	if code := runOptionsChain([]string{"--lookup", "DEMO", "2026-08-21", "indicative"}, &out, &diagnostic); code != 1 || out.Len() != 0 || diagnostic.String() != "options-chain: invalid_configuration\n" {
		t.Fatal("explicit lookup did not refuse invalid configuration")
	}
}

func TestOptionsChainLookupOutputFailure(t *testing.T) {
	args := []string{"DEMO", "2026-08-21", "opra"}
	var diagnostic bytes.Buffer
	loads, reads := 0, 0
	load := func() (optionsPaperConfig, error) { loads++; return parseOptionsPaperEnv(mockOptionsEnv) }
	read := func(context.Context, optionsPaperConfig, string, string, string, broker.OptionsChainFilters) (broker.OptionsReadReport, error) {
		reads++
		return broker.OptionsReadReport{Text: "synthetic report\n"}, nil
	}
	if code := runOptionsChainLookup(context.Background(), args, nil, &diagnostic, load, read); code != 1 || loads != 0 || reads != 0 || diagnostic.String() != "options-chain: output_error\n" {
		t.Fatal("nil output did not fail before reading")
	}
	diagnostic.Reset()
	if code := runOptionsChainLookup(context.Background(), args, optionsFixtureShortWriter{}, &diagnostic, load, read); code != 1 || loads != 1 || reads != 1 || diagnostic.String() != "options-chain: output_error\n" {
		t.Fatal("short output did not fail")
	}
}

func TestOptionsChainLookupFlagParsing(t *testing.T) {
	got, err := parseOptionsChainLookupArgs([]string{
		"--type", "call", "AAPL", "2026-08-21", "indicative",
		"--strike-min=190.5", "--strike-max", "210", "--max-pages", "50", "--json",
	})
	want := optionsChainLookupSelection{
		underlying: "AAPL", expiry: "2026-08-21", feed: "indicative",
		filters: broker.OptionsChainFilters{StrikeMin: "190.5", StrikeMax: "210", Type: "call", MaxPages: 50}, json: true,
	}
	if err != nil || got != want {
		t.Fatalf("parsed selection=%+v err=%v", got, err)
	}
	for _, args := range [][]string{
		{"AAPL", "2026-08-21", "indicative", "--strike-min"},
		{"AAPL", "2026-08-21", "indicative", "--strike-min="},
		{"AAPL", "2026-08-21", "indicative", "--strike-min", "NaN"},
		{"AAPL", "2026-08-21", "indicative", "--strike-min", "1e2"},
		{"AAPL", "2026-08-21", "indicative", "--strike-min", "210", "--strike-max", "200"},
		{"AAPL", "2026-08-21", "indicative", "--type", "CALL"},
		{"AAPL", "2026-08-21", "indicative", "--max-pages", "0"},
		{"AAPL", "2026-08-21", "indicative", "--max-pages", "51"},
		{"AAPL", "2026-08-21", "indicative", "--max-pages", "2", "--max-pages", "3"},
		{"AAPL", "2026-08-21", "indicative", "--json=true"},
		{"AAPL", "2026-08-21", "indicative", "--unknown"},
	} {
		if _, err := parseOptionsChainLookupArgs(args); err == nil {
			t.Fatalf("invalid arguments accepted: %q", args)
		}
	}
}

func TestOptionsChainLookupJSON(t *testing.T) {
	credentials, _ := parseOptionsPaperEnv(mockOptionsEnv)
	var out, diagnostic bytes.Buffer
	reads := 0
	read := func(_ context.Context, got optionsPaperConfig, root, expiry, feed string, filters broker.OptionsChainFilters) (broker.OptionsReadReport, error) {
		reads++
		if got != credentials || root != "AAPL" || expiry != "2026-08-21" || feed != "opra" || filters.Type != "put" || filters.MaxPages != 20 {
			t.Fatal("JSON lookup lost selected filters")
		}
		return broker.OptionsReadReport{Text: "synthetic report\n", Records: 1, Pages: 2}, nil
	}
	args := []string{"AAPL", "2026-08-21", "opra", "--type=put", "--json"}
	if code := runOptionsChainLookup(context.Background(), args, &out, &diagnostic, func() (optionsPaperConfig, error) { return credentials, nil }, read); code != 0 || diagnostic.Len() != 0 || reads != 1 {
		t.Fatal("JSON lookup failed")
	}
	var got optionsChainJSONReport
	if err := json.Unmarshal(out.Bytes(), &got); err != nil || got.Underlying != "AAPL" || got.Type != "put" || got.Records != 1 || got.Pages != 2 || !strings.Contains(got.Text, "EXPLICIT READ-ONLY") || strings.Contains(out.String(), "synthetic-secret") {
		t.Fatal("JSON output was malformed or included unsafe content")
	}
}
