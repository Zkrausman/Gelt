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
	dir, err := os.MkdirTemp(t.TempDir(), "private-")
	if err != nil {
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
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), "benchStatus(s.bench)") {
		t.Fatal("missing Cobalt state binding")
	}
	renderBench726(t, ctx, page.Body.String(), state.Body.Bytes())
	if elapsed := time.Since(start); elapsed >= 4*time.Second {
		t.Fatalf("compiled export and console took %s", elapsed)
	} else {
		t.Logf("compiled export and console: %s", elapsed)
	}
}

// Exercise the embedded renderer rather than matching literals in its source.
// Node's built-ins suffice on the Go runner. The optional pinned browser pass
// additionally executes the entire document, fulfilling both GETs in memory.
func renderBench726(t *testing.T, ctx context.Context, page string, state []byte) {
	t.Helper()
	input, err := json.Marshal(struct {
		Page    string          `json:"page"`
		State   json.RawMessage `json:"state"`
		Browser bool            `json:"browser"`
	}{page, state, os.Getenv("GELT_TEST_BENCH_BROWSER") == "1"})
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, "node", "-e", benchRenderer726) // #nosec G204 -- fixed local test program, synthetic stdin
	cmd.Dir = "../.."
	cmd.Env = []string{"HOME=" + t.TempDir(), "PATH=" + os.Getenv("PATH")}
	cmd.Stdin = bytes.NewReader(input)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("rendering the exported summary: %v: %s", err, output)
	}
}

const benchRenderer726 = `
const assert = require("node:assert/strict");
const {page, state, browser} = JSON.parse(require("node:fs").readFileSync(0,"utf8"));
const expected = [
  ["f8dc7ebc","-12.35%","16.50%"], ["Batch 17","0.00%","4.50%"],
  ["Batch 18","9.07%","0.00%"], ["Batch 20","10.20%","7.99%"]
];
function check(text, rows) {
  assert.doesNotMatch(text,/UNAVAILABLE/i);
  for(const label of ["NOT_QUALIFIED","tier3_locked: true","ROUTE_SHADOW_ONLY",
    "OwnerBTCFloor · separate","Strict Unseen Holdout FAIL","Train+Val only","Synthetic fixture"])
    assert(text.includes(label),label);
  assert.deepEqual(rows,expected);
}
class Element {
  children = [];
  textContent = "";
  append(child){this.children.push(child)}
  replaceChildren(){this.children=[]}
  text(){return [this.textContent,...this.children.map(c=>c.text())].join(" ")}
  find(cls){return [...(this.className===cls?[this]:[]),...this.children.flatMap(c=>c.find(cls))]}
}
const root = new Element();
const document = {createElement:()=>new Element(),querySelector:s=>{
  assert.equal(s,"#bench>div");
  return root;
}};
function source(start,end) {
  const i=page.indexOf(start), j=page.indexOf(end,i);
  assert(i>=0 && j>i);
  return page.slice(i,j);
}
const renderer=source("function add(parent,","function line(parent,")+
  source("function benchStatus(","function fleet(rows)")+"benchStatus(state.bench)";
require("node:vm").runInNewContext(renderer,{document,state},{timeout:500});
check(root.text(),root.find("result").map(r=>[r.children[0].textContent,
  ...r.children.slice(1).map(c=>c.children[0].textContent)]));

async function browserProof(){
  const {chromium}=require("./tests/research-browser/node_modules/playwright");
  const instance=await chromium.launch({channel:"chrome",chromiumSandbox:true});
  try {
    const tab=await instance.newPage();
    const origin="http://127.0.0.1";
    const unexpected=[];
    await tab.addInitScript(()=>{window.EventSource=undefined});
    await tab.route("**/*",route=>{
      const url=route.request().url();
      if(url===origin+"/")return route.fulfill({contentType:"text/html",body:page});
      if(url===origin+"/api/state")return route.fulfill({json:state});
      unexpected.push(url);
      return route.abort();
    });
    await tab.goto(origin+"/");
    const strip=tab.locator("#bench");
    await strip.locator(".result").last().waitFor({state:"visible",timeout:1000});
    check(await strip.innerText(),await strip.locator(".result").evaluateAll(
      rows=>rows.map(r=>Array.from(r.querySelectorAll("strong,b"),n=>n.innerText))));
    assert.deepEqual(unexpected,[]);
  } finally {await instance.close()}
}
if(browser)browserProof().catch(e=>{console.error(e);process.exitCode=1});
`
