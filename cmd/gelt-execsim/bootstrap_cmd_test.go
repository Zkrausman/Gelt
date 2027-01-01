package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gelt/internal/simulation"
)

const bootstrapJSON = `{
 "tier3_locked":true,"seed":951,"block_len":2,"trials":20,
 "returns":[
  {"timestamp":"2025-09-04","return":-0.25},
  {"timestamp":"2025-09-05","return":0.125},
  {"timestamp":"2025-09-08","return":-0.125},
  {"timestamp":"2025-09-09","return":0.25},
  {"timestamp":"2025-09-10","return":0.5}
 ]}`

func TestBootstrapAuditCLI(t *testing.T) {
	root := makerTempDir(t)
	t.Chdir(root)
	if err := os.Mkdir("--bootstrap-audit", 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "--bootstrap-audit", "returns.json")
	audit := func(data string) (simulation.BootstrapReport, string) {
		t.Helper()
		writeMakerSample(t, path, data)
		var out, diag bytes.Buffer
		if err := run([]string{"bootstrap-audit", path}, nil, &out, &diag); err != nil || diag.Len() != 0 {
			t.Fatal(err, diag.String())
		}
		var got simulation.BootstrapReport
		if err := json.Unmarshal(out.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		return got, out.String()
	}
	got, first := audit(bootstrapJSON)
	path = "--bootstrap-audit/returns.json"
	_, second := audit(bootstrapJSON)
	if first != second || got.Schema != "gelt.execsim.bootstrap_audit.v1" || !got.Tier3Locked || got.Seed != 951 ||
		got.BlockLen != 2 || got.Trials != 20 || got.Sessions != 5 || got.FeeDragBPSPerSession != 0 ||
		got.StartingEquityUSD != 500 || got.BreakerUSD != 425 || got.BreakerTouchProbability != 0.45 ||
		got.P95MaxDrawdownPct != 37.70751953125 || got.NetReturnPct.P50 != 15.3564453125 {
		t.Fatal(first, second)
	}
	full, _ := audit(strings.Replace(bootstrapJSON, `"block_len":2`, `"block_len":5`, 1))
	if full.NetReturnPct == got.NetReturnPct || full.BreakerTouchProbability != 1 {
		t.Fatal(full)
	}
	const gain = `{"tier3_locked":true,"seed":0,"trials":100,"block_len":1,
		"returns":[{"timestamp":"2025-09-10","return":0.125}]}`
	positive, _ := audit(gain)
	if positive.BreakerTouchProbability != 0 || positive.NetReturnPct.P5 != 12.5 || positive.P95MaxDrawdownPct != 0 {
		t.Fatal(positive)
	}
	loss, _ := audit(strings.Replace(gain, "0.125", "-0.25", 1))
	if loss.BreakerTouchProbability != 1 || loss.NetReturnPct.P95 != -25 {
		t.Fatal(loss)
	}
	drag, _ := audit(strings.Replace(gain, `"seed":0`, `"seed":0,"fee_drag_bps_per_session":3750`, 1))
	if drag.FeeDragBPSPerSession != 3750 || drag.NetReturnPct != loss.NetReturnPct || drag.BreakerTouchProbability != 1 {
		t.Fatal(drag)
	}
	if err := run([]string{"bootstrap-audit", path}, nil, makerBrokenWriter{}, io.Discard); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatal(err)
	}
}

func rejectBootstrap(t *testing.T, args ...string) {
	t.Helper()
	var out, diag bytes.Buffer
	err := run(append([]string{"bootstrap-audit"}, args...), nil, &out, &diag)
	if err == nil || out.Len() != 0 || diag.Len() != 0 {
		t.Fatal(args, err, out.String(), diag.String())
	}
}

func TestBootstrapAuditInvalidFixtures(t *testing.T) {
	path := filepath.Join(makerTempDir(t), "returns.json")
	for _, pair := range [][2]string{
		{`"tier3_locked":true`, `"tier3_locked":false`},
		{`"tier3_locked":true,`, ""},
		{`"tier3_locked":true`, `"tier3_locked":false,"tier3_locked":true`},
		{`"seed":951,`, ""}, {`"seed":951`, `"seed":null`},
		{`"seed":951`, `"seed":-1`}, {`"trials":20`, `"trials":100001`},
		{`"trials":20`, `"trials":0`}, {`"block_len":2`, `"block_len":-1`},
		{`"block_len":2`, `"block_len":6`}, {`"returns":`, `"unknown":0,"returns":`},
		{`"returns":`, `"fee_drag_bps_per_session":-1,"returns":`},
		{`"returns":`, `"fee_drag_bps_per_session":null,"returns":`},
		{"2025-09-10", "2025-09-11"}, {"2025-09-10", "2025-09-09"},
		{"-0.25", "1e999"}, {"-0.25", "NaN"}, {"-0.25", "null"},
		{`"return":-0.25`, `"return":0,"return":-0.25`},
		{`,"return":-0.25`, ""},
	} {
		data := strings.Replace(bootstrapJSON, pair[0], pair[1], 1)
		if data == bootstrapJSON {
			t.Fatal("unchanged mutation", pair)
		}
		writeMakerSample(t, path, data)
		rejectBootstrap(t, path)
	}
	for _, data := range []string{bootstrapJSON + " {}", `{"tier3_locked":true,"seed":1,"block_len":1,"trials":1,"returns":[]}`} {
		writeMakerSample(t, path, data)
		rejectBootstrap(t, path)
	}
}

func TestBootstrapAuditPaths(t *testing.T) {
	root := makerTempDir(t)
	path := filepath.Join(root, "returns.json")
	writeMakerSample(t, path, bootstrapJSON)
	rejectBootstrap(t)
	rejectBootstrap(t, path, path)
	rejectBootstrap(t, "-")
	rejectBootstrap(t, root+"/../"+filepath.Base(root)+"/returns.json")
	sealed := filepath.Join(root, "Sealed-Holdout-fixture")
	if err := os.Mkdir(sealed, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{filepath.Join(sealed, "returns.json"), filepath.Join(root, "x-sealed-holdout-data.json")} {
		writeMakerSample(t, name, bootstrapJSON)
		rejectBootstrap(t, name)
	}
	alias := filepath.Join(root, "alias.json")
	if err := os.Symlink(filepath.Join(sealed, "returns.json"), alias); err != nil {
		t.Fatal(err)
	}
	rejectBootstrap(t, alias)
	t.Chdir(sealed)
	rejectBootstrap(t, "returns.json")
}
