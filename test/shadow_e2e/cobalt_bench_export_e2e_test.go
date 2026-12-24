//go:build linux

package shadow_e2e

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gelt/pkg/server"
)

// Exercise the real dispatch and read-only console in memory. No service,
// external report, credentials, or live clock directory is involved.
func TestCobaltBenchExportRoundTrip(t *testing.T) {
	bin := benchBinary704(t)
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "bench.json")
	t.Setenv("GELT_COBALT_OPTIONS_DIR", "")
	t.Setenv("GELT_COBALT_ETF_FORWARD", "")
	t.Setenv("GELT_COBALT_BENCH_SUMMARY", path)

	// Time the compiled-binary operation and consumer, excluding compilation.
	start := time.Now()
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, // #nosec G204 -- built above from the local command
		"-evidence", "synthetic", "-op", "export-cobalt-bench",
		"-lead-net", "-12.345", "-lead-dd", "16.50",
		"-batch17-net", "0", "-batch17-dd", "4.5",
		"-batch18-net", "9.07", "-batch18-dd", "0",
		"-batch20-net", "10.2", "-batch20-dd", "7.99",
		"-out", path)
	cmd.Dir = dir
	cmd.Env = []string{"HOME=" + dir, "PATH=" + dir}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.Output()
	if err != nil || stderr.Len() != 0 {
		t.Fatalf("export failed: %v %s", err, stderr.String())
	}

	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	info, err := root.Lstat("bench.json")
	if err != nil || info.Mode() != 0600 || info.Size() > 64<<10 {
		t.Fatal("expected private bounded regular export")
	}
	raw, err := root.ReadFile("bench.json")
	if err != nil {
		t.Fatal(err)
	}
	var receipt struct {
		SHA256 string `json:"sha256"`
	}
	if json.Unmarshal(stdout, &receipt) != nil ||
		receipt.SHA256 != fmt.Sprintf("%x", sha256.Sum256(raw)) || bytes.Contains(stdout, []byte(dir)) {
		t.Fatal("missing, inaccurate or disclosing receipt")
	}

	h := server.NewCobaltConsole(server.CobaltFiles{})
	state := httptest.NewRecorder()
	h.ServeHTTP(state, httptest.NewRequest(http.MethodGet, "/api/state", nil))
	var view struct {
		Bench struct {
			Status     string                       `json:"status"`
			Evidence   string                       `json:"evidence"`
			LeadID     string                       `json:"lead_id"`
			Holdout    string                       `json:"holdout_result"`
			Scope      string                       `json:"bench_scope"`
			Locked     bool                         `json:"tier3_locked"`
			Route      string                       `json:"route"`
			OwnerFloor string                       `json:"owner_btc_floor"`
			Results    map[string]map[string]string `json:"results"`
		} `json:"bench"`
	}
	if state.Code != http.StatusOK || json.Unmarshal(state.Body.Bytes(), &view) != nil ||
		strings.Contains(state.Body.String(), dir) {
		t.Fatal("invalid state response")
	}
	b := view.Bench
	if b.Status != "NOT_QUALIFIED" || b.Evidence != "synthetic" || !b.Locked ||
		b.Route != "ROUTE_SHADOW_ONLY" || b.OwnerFloor != "0.000207247" ||
		b.LeadID != "f8dc7ebc" || b.Holdout != "FAIL" || b.Scope != "Train+Val only" ||
		len(b.Results) != 4 {
		t.Fatalf("missing qualification state or policy: %+v", b)
	}
	for name, want := range map[string][2]string{
		"lead": {"-12.35", "16.50"}, "batch17": {"0.00", "4.50"},
		"batch18": {"9.07", "0.00"}, "batch20": {"10.20", "7.99"},
	} {
		got := b.Results[name]
		if len(got) != 2 || got["net_pct"] != want[0] || got["max_dd_pct"] != want[1] {
			t.Errorf("console %s: got %v want %v", name, got, want)
		}
	}
	page := httptest.NewRecorder()
	h.ServeHTTP(page, httptest.NewRequest(http.MethodGet, "/", nil))
	for _, piece := range []string{"benchStatus(s.bench)", "NOT_QUALIFIED", "tier3_locked: true",
		"ROUTE_SHADOW_ONLY", "OwnerBTCFloor · separate", "Strict Unseen Holdout FAIL"} {
		if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), piece) {
			t.Errorf("missing Cobalt rendering contract %q", piece)
		}
	}
	if elapsed := time.Since(start); elapsed >= 4*time.Second {
		t.Fatalf("compiled export and console took %s", elapsed)
	} else {
		t.Logf("compiled export and console: %s", elapsed)
	}
}
