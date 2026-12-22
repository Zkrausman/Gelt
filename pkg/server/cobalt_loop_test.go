package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gelt/internal/lifecycle"
	"gelt/internal/money"
)

func loopFixture() lifecycle.Snapshot {
	at := time.Date(2026, 5, 12, 16, 0, 0, 0, time.UTC)
	s := lifecycle.Snapshot{Schema: "gelt.lifecycle.snapshot.v1", Mode: "replay", Policy: "lifecycle.policy.v2", Locked: true, Generated: at, Stages: map[string]string{}, Allocations: map[string]money.Decimal{"rotation": money.MustParse("0.45")}, Cash: money.MustParse("0.55")}
	for i, id := range []string{"breakout", "rotation", "reversal", "reversal"} {
		r := lifecycle.Receipt{Schema: "gelt.lifecycle.receipt.v1", At: at, Seq: i + 1, ID: id, Mode: s.Mode, Policy: s.Policy, Digest: strings.Repeat("a", 64), Key: fmt.Sprintf("%064x", i+1), Reason: "HOLD"}
		switch i {
		case 0:
			r.From, r.To = "shadow_active", "shadow_active"
			r.Metrics = map[string]string{"shadow_forward_days": "6", "shadow_trades": "13"}
		case 1:
			r.From, r.To = "paper_allocated", "paper_allocated"
			r.Metrics = map[string]string{"paper_days": "9", "slippage_drift_bps": "-5/3", "slow_loss": "1/3", "fast_up": "0", "fast_down": "2.75"}
		case 2:
			r.From, r.To, r.Reason = "paper_allocated", "demoted", "ALPHA_DECAY"
			r.At = at.Add(-24 * time.Hour)
		case 3:
			r.From, r.To, r.Reason = "demoted", "demoted", "COOLDOWN"
			r.Metrics = map[string]string{"clean_bars": "1"}
		}
		s.Stages[id] = r.To
		s.Recent = append(s.Recent, r)
	}
	return s
}

func loopRaw(t *testing.T, s lifecycle.Snapshot) string {
	t.Helper()
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestCobaltLoop(t *testing.T) {
	s := loopFixture()
	h := NewCobaltConsole(CobaltFiles{Lifecycle: terminalFixture(t, loopRaw(t, s))})
	for _, method := range []string{"POST", "PUT", "PATCH", "DELETE", "OPTIONS"} {
		opsRequest(t, h, method, "/api/state", http.StatusMethodNotAllowed)
	}
	body := opsRequest(t, h, "GET", "/api/state", 200)
	for _, want := range []string{`"Shadow":1`, `"Paper":1`, `"Demoted":1`, `"Days":6`, `"Trades":13`, `"PaperDays":9`, `"Clean":1`, `"Trigger":"ALPHA_DECAY"`, `"Drift":"-1.6667"`, `"Slow":"0.3333"`, `"Up":"0.0000"`, `"Down":"2.7500"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing %s in %s", want, body)
		}
	}
	for _, bad := range []string{"5/3", "1/3", "rule_digest", "idempotency_key", "owner_grant"} {
		if strings.Contains(body, bad) {
			t.Fatal(bad)
		}
	}
	for _, reason := range []string{"FAST_BREAK", "DRAWDOWN_BREACH", "SLIPPAGE_DRIFT", "SAFETY_REQUEST"} {
		s.Recent[2].Reason = reason
		if reason == "SAFETY_REQUEST" {
			reason = ""
		}
		if v := decodeLoop([]byte(loopRaw(t, s))); v == nil || v.Rows[1].Trigger != reason {
			t.Fatal(reason, v)
		}
	}
}

func TestCobaltLoopUnavailable(t *testing.T) {
	s := loopFixture()
	s.Recent[1].Metrics = map[string]string{"slippage_drift_bps": "bad", "slow_loss": "-1"}
	s.Recent = s.Recent[:2]
	v := decodeLoop([]byte(loopRaw(t, s)))
	if v == nil || v.Rows[1].Trigger != "" || v.Rows[2].Drift != nil || v.Rows[2].Slow != nil || v.Rows[2].PaperDays != nil {
		t.Fatal(v)
	}
	raw := loopRaw(t, s)
	for _, bad := range []string{"{}", strings.Replace(raw, "policy.v2", "policy.v1", 1), strings.Replace(raw, `"tier3_locked":true`, `"tier3_locked":false`, 1), strings.Replace(raw, `"tier3_locked":true`, `"tier3_locked":false,"tier3_locked":true`, 1), strings.Replace(raw, `"shadow_active"`, `"paused"`, 1)} {
		if decodeLoop([]byte(bad)) != nil {
			t.Fatal("accepted invalid snapshot")
		}
	}
}

func TestCobaltLoopSameBarRefresh(t *testing.T) {
	s := loopFixture()
	s.Generated = s.Generated.Add(time.Second)
	v := decodeLoop([]byte(loopRaw(t, s)))
	if v == nil || v.Rows[1].ReceiptAt == nil || !v.Rows[1].ReceiptAt.Equal(s.Recent[3].At) || v.Rows[1].Trigger != "ALPHA_DECAY" || v.Rows[1].Clean == nil || *v.Rows[1].Clean != 1 || v.Rows[2].Drift == nil {
		t.Fatal("same-bar refresh lost committed evidence")
	}
}

// Exercise the committed writer, including Python's canonical float encoding.
// All inputs and exports live under t.TempDir.
func factoryFixture(t *testing.T) (string, string, string) {
	t.Helper()
	dir := t.TempDir()
	cmd := exec.Command("python3", "-IBS", "-c", `
import sys
sys.path.insert(0, "../..")
from research.factory.test_factory import Path, fixture, publish, gen, cli, encode, socket, patch
root = Path(sys.stdin.read())
lake = root / "lake"
batch = list(gen.grammar())
batch[0]["requires"] = ["private-gap", "other-gap"]
separators = "\u2028\u2029" + r"\u2028\u2029" + "\\" + "\u2028"
batch[1]["rationale"] = "private-prompt <&>" + separators
batch[0]["citations"] = ["private-citation" + separators]
proposals = root / "input"
proposals.write_bytes(b"".join(map(encode, batch)))
with patch.object(socket, "socket", side_effect=AssertionError("offline")):
    pin = publish(lake, fixture(lake))
    args = cli.arguments(["run", "--lake", str(lake), "--manifest-sha256", pin,
        "--ledger", str(root / "ledger.jsonl"), "--out-manifests", str(root / "unused"),
        "--proposals", str(proposals)])
    assert cli.run(args)["screening"] == "RETROSPECTIVE_TRAIN_VAL_ONLY"
    args.lake = root / "second"
    meta = fixture(args.lake, days=180)
    args.manifest_sha256 = publish(args.lake, meta)
    (args.lake / (meta["trainval"]["ETH/USD"] + ".json")).unlink()
    assert cli.run(args)["screening"] == "NOT_SCORED"
`)
	cmd.Stdin = strings.NewReader(dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("synthetic factory: %v %s", err, out)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	read := func(name string) string {
		raw, err := root.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	return dir, read("ledger.jsonl"), read("missing_primitives.jsonl")
}

func TestCobaltFactory(t *testing.T) {
	dir, ledger, receipts := factoryFixture(t)
	// The writer must preserve real separators, literal escape text, and
	// a separator immediately following an escaped backslash.
	const encoded = "\u2028\u2029" + `\\u2028\\u2029\\` + "\u2028"
	if !strings.Contains(ledger, encoded) || !strings.Contains(receipts, encoded) {
		t.Fatal("missing separator fixture")
	}
	t.Setenv("GELT_COBALT_FACTORY_DIR", dir)
	snap := loopFixture()
	snap.Stages["eligible"] = "qualified"
	h := NewCobaltConsole(CobaltFiles{Lifecycle: terminalFixture(t, loopRaw(t, snap))})
	if !strings.Contains(opsRequest(t, h, "GET", "/", 200), `["Hypotheses tested",view?.Factory?.Screened]`) {
		t.Fatal("factory card binding missing")
	}
	get := func() string { return opsRequest(t, h, "GET", "/api/state", 200) }
	body := get()
	if !strings.Contains(body, `"Factory":{"Screened":2,"Refused":4,"MissingPrimitiveIDs":2}`) || !strings.Contains(body, `"Qualified":1`) {
		t.Fatal("missing separate factory and lifecycle counts", body)
	}
	for _, private := range []string{dir, "private", "sha256", "citations", "rationale", "SYNTHETIC", "BTC/USD"} {
		if strings.Contains(body, private) {
			t.Fatal("leaked factory data")
		}
	}
	for _, method := range []string{"POST", "PUT", "PATCH", "DELETE"} {
		opsRequest(t, h, method, "/api/state", 405)
	}
	path := filepath.Join(dir, "missing_primitives.jsonl")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(get(), `"Factory":null`) {
		t.Fatal("missing receipt file")
	}
	if err := os.Symlink(filepath.Join(dir, "ledger.jsonl"), path); err != nil {
		t.Fatal(err)
	}
	if readFactory(dir) != nil || readFactory("") != nil || readFactory(".") != nil {
		t.Fatal("accepted unsafe source")
	}
	// A new hash alone cannot turn inconsistent results into tests.
	lines := strings.Split(ledger, "\n")
	first := lines[0] + "\n"
	receipt := strings.Split(receipts, "\n")[0] + "\n"
	for _, change := range []func(factoryObject){
		func(r factoryObject) { r["family"] = factoryObject{"bogus": true} },
		func(r factoryObject) { r["missing_count"] = 0 },
		func(r factoryObject) { r["status"] = "QUALIFIED" },
		func(r factoryObject) { r["screening"] = "NOT_SCORED" },
		func(r factoryObject) { r["family_sha256"] = strings.Repeat("f", 64) },
		func(r factoryObject) { a := r["candidates"].([]any); a[0] = a[1] },
	} {
		var row factoryObject
		if err := json.Unmarshal([]byte(lines[1]), &row); err != nil {
			t.Fatal(err)
		}
		change(row["data"].(factoryObject))
		delete(row, "sha256")
		row["sha256"] = factoryID(row)
		if decodeFactory(append([]byte(first), factoryBytes(row)...), []byte(receipt)) != nil {
			t.Fatal("accepted inconsistent result")
		}
	}
	for _, tc := range []struct{ ledger, receipts string }{
		{"", receipts}, {ledger, ""}, {ledger, receipts + receipts}, {ledger, receipts + "{"},
		{ledger[:len(ledger)-1], receipts}, {strings.Split(ledger, "\n")[0] + "\n", receipts},
		{strings.Replace(ledger, "private-prompt", "tampered", 1), receipts},
		{strings.Replace(ledger, `"event":`, `"event":"REGISTER","event":`, 1), receipts},
		{ledger + ledger, receipts + receipts},
		{strings.Replace(ledger, "\u2028", `\u2028`, 1), receipts},
		{strings.Replace(ledger, `\\u2029`, "\u2029", 1), receipts},
		{ledger, strings.Replace(receipts, "\u2029", `\u2029`, 1)},
		{ledger, strings.Replace(receipts, "private-gap", "unknown", 1)},
	} {
		if decodeFactory([]byte(tc.ledger), []byte(tc.receipts)) != nil {
			t.Fatal("accepted malformed pair")
		}
	}
	for _, name := range []string{"ledger.jsonl", "missing_primitives.jsonl"} {
		tmp := t.TempDir()
		for file, data := range map[string]string{"ledger.jsonl": ledger, "missing_primitives.jsonl": receipts} {
			if file == name {
				data = strings.Repeat("x", factoryLimit+1)
			}
			if err := os.WriteFile(filepath.Join(tmp, file), []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
		}
		if readFactory(tmp) != nil {
			t.Fatal("accepted oversized", name)
		}
	}
}

func TestCobaltFactoryMetrics(t *testing.T) {
	p := json.Number("0.125")
	for _, m := range []factoryObject{
		{"limitation": "ZERO_VARIANCE"},
		{"pbo": p, "limitation": "INSUFFICIENT_SAMPLES"},
		{"pbo": p, "spa": p, "reality_check": p},
	} {
		if !validFactoryMetrics(m) {
			t.Fatal("rejected factory metrics")
		}
	}
	for _, m := range []factoryObject{
		{"limitation": "bogus"},
		{"pbo": p, "spa": p},
		{"pbo": p, "spa": json.Number("1.1"), "reality_check": p},
	} {
		if validFactoryMetrics(m) {
			t.Fatal("accepted malformed family metrics")
		}
	}
}
