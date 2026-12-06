package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"gelt/pkg/broker"
)

func TestPaperAccountDiagnostic(t *testing.T) {
	const origin = "https://paper-api.alpaca.markets"
	for _, tc := range []struct {
		name, base, key, secret string
		args                    []string
		readErr                 error
		wantErr                 string
		wantCalls               int
	}{
		{"success", origin + "/v2/", "test-key", "test-secret", nil, nil, "", 1},
		{"live", "https://api.alpaca.markets", "test-key", "test-secret", nil, nil, "invalid_configuration", 0},
		{"missing-url", "", "test-key", "test-secret", nil, nil, "invalid_configuration", 0},
		{"url-canary", origin + "?private-canary", "test-key", "test-secret", nil, nil, "invalid_configuration", 0},
		{"missing-key", origin, "", "test-secret", nil, nil, "invalid_configuration", 0},
		{"missing-secret", origin, "test-key", "", nil, nil, "invalid_configuration", 0},
		{"unexpected-arg", origin, "test-key", "test-secret", []string{"private-canary"}, nil, "invalid_arguments", 0},
		{"reader-config", origin, "test-key", "test-secret", nil, broker.ErrPaperAccountConfig, "invalid_configuration", 1},
		{"reader-invalid-response", origin, "test-key", "test-secret", nil, broker.ErrPaperAccountResponse, "invalid_response", 1},
		{"reader-unavailable", origin, "test-key", "test-secret", nil, broker.ErrPaperAccountUnavailable, "read_unavailable", 1},
		{"unknown-error", origin, "test-key", "test-secret", nil, errors.New("private-canary"), "read_unavailable", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := map[string]string{"APCA_API_BASE_URL": tc.base, "APCA_API_KEY_ID": tc.key, "APCA_API_SECRET_KEY": tc.secret}
			var out, diagnostic bytes.Buffer
			calls := 0
			ctx := context.Background()
			code := runPaperAccountDiagnostic(ctx, tc.args, &out, &diagnostic, func(k string) string { return env[k] }, func(gotCtx context.Context, base, key, secret string) error {
				calls++
				if gotCtx != ctx || base != origin || key != tc.key || secret != tc.secret {
					t.Fatal("unexpected read arguments")
				}
				return tc.readErr
			})
			if calls != tc.wantCalls {
				t.Fatalf("read calls = %d, want %d", calls, tc.wantCalls)
			}
			if tc.wantErr == "" {
				if code != 0 || out.String() != paperAccountSuccess || diagnostic.Len() != 0 {
					t.Fatal("invalid success")
				}
			} else if code != 1 || out.Len() != 0 || diagnostic.String() != "paper-account: "+tc.wantErr+"\n" {
				t.Fatal("invalid sanitized failure")
			}
		})
	}
}

type paperShortWriter struct{}

func (paperShortWriter) Write(p []byte) (int, error) { return len(p) - 1, nil }

func TestPaperAccountDiagnosticOutput(t *testing.T) {
	for _, out := range []io.Writer{nil, paperShortWriter{}} {
		var diagnostic bytes.Buffer
		calls := 0
		code := runPaperAccountDiagnostic(context.Background(), nil, out, &diagnostic, func(k string) string {
			if k == "APCA_API_BASE_URL" {
				return "https://paper-api.alpaca.markets"
			}
			return "synthetic"
		}, func(context.Context, string, string, string) error { calls++; return nil })
		if code != 1 || diagnostic.String() != "paper-account: output_error\n" || (out == nil && calls != 0) || (out != nil && calls != 1) {
			t.Fatal("incorrect output failure")
		}
	}
}

func TestPaperAccountHelp(t *testing.T) {
	for _, args := range [][]string{{"help", "paper-account"}, {"--help", "paper-account"}, {"-h", "paper-account"}, {"paper-account", "--help"}, {"paper-account", "-h"}} {
		var out, diagnostic bytes.Buffer
		if handled, code := runOfflineHelp(args, &out, &diagnostic); !handled || code != 0 || out.String() != paperAccountHelp || diagnostic.Len() != 0 {
			t.Fatal("incorrect static help")
		}
	}
	if !strings.Contains(globalHelp(Version), "paper-account") || strings.Contains(offlineChooserHelp, "paper-account") {
		t.Fatal("incorrect network command discovery")
	}
}

func TestPaperAccountProductionConfigurationRejectsWithoutNetwork(t *testing.T) {
	t.Setenv("APCA_API_BASE_URL", "https://paper-api.alpaca.markets")
	t.Setenv("APCA_API_KEY_ID", "synthetic-invalid\nkey")
	t.Setenv("APCA_API_SECRET_KEY", "synthetic-secret")
	var out, diagnostic bytes.Buffer
	if code := runPaperAccount(nil, &out, &diagnostic); code != 1 || out.Len() != 0 || diagnostic.String() != "paper-account: invalid_configuration\n" {
		t.Fatal("production wrapper must reject malformed credential headers")
	}
}
