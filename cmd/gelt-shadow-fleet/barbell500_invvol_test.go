package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestInvVolBenchIsolation(t *testing.T) {
	const name = "barbell500-volcap-lowvol-invvol"
	const pin = "2d5b913c232e38d5042af0bab3268f76b85b8277ef04c50f569c027407906d7d"
	raw, err := os.ReadFile("manifests/candidates/qualification/" + name + ".json")
	if err != nil || string(raw) != invVolManifest || fmt.Sprintf("%x", sha256.Sum256(raw)) != pin || invVolPin != pin {
		t.Fatal("invvol pin", err)
	}
	ref, err := os.ReadFile("../../docs/research/batch23-btcgate-invvol.json")
	var manifest struct {
		Status, Candidate, Route, Scope string
		Tier3Locked                     bool   `json:"tier3_locked"`
		Reference                       string `json:"reference_sha256"`
		ETF, Crypto                     struct {
			Strategy string
			Buy      int `json:"entry_bps"`
			Sell     int `json:"exit_bps"`
		}
	}
	if err != nil || json.Unmarshal(raw, &manifest) != nil || manifest.Reference != fmt.Sprintf("%x", sha256.Sum256(ref)) ||
		manifest.Status != "NOT_QUALIFIED" || !manifest.Tier3Locked || manifest.Route != "ROUTE_SHADOW_ONLY" ||
		manifest.Scope != "Train+Val" || manifest.Candidate != name || manifest.ETF.Strategy != "macro6_lowvol_60" ||
		manifest.Crypto.Strategy != "crypto_55_20_volcap" || manifest.ETF.Buy != 5 || manifest.ETF.Sell != 5 ||
		manifest.Crypto.Buy != 25 || manifest.Crypto.Sell != 25 {
		t.Fatal("Batch 23 contract drift", err)
	}

	path := filepath.Join(collectorScratch(t), "invvol.json")
	args := []string{"-op", barbellBenchOp, "-etf-tape", weekendTape(t, false), "-crypto-tape", weekendTape(t, true), "-out", path}
	for _, bad := range [][]string{
		{"-invvol", "-variant", "spyscale"}, {"--variant=spyscale", "--invvol=true"},
		{"-spyscale", "-invvol"}, {"-invvol", "-spyscale"}, {"-invvol=false"}, {"-invvol", "--invvol=true"},
		{"-variant", "invvol"}, {"-invvol", "-manifest", "custom"}, {"-invvol", "-lag", "1"},
		{"-invvol", "-op", "replay-barbell500"}, {"-invvol", "-enforce-breaker=false"},
	} {
		var out bytes.Buffer
		if err := replayBarbellBench(append(slices.Clone(args), bad...), &out); err != errOperator || out.Len() != 0 {
			t.Fatal("accepted", bad)
		}
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("refusal wrote output")
	}
	var out bytes.Buffer
	if err := replayBarbellBench(append(args, "--invvol=true"), &out); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Clean(path))
	var got barbellBenchReport
	if err != nil || json.Unmarshal(data, &got) != nil || got.ManifestSHA256 != pin || got.Candidate != name ||
		got.Status != "NOT_QUALIFIED" || got.EnforceBreaker || !got.Tier3Locked || got.Route != "ROUTE_SHADOW_ONLY" ||
		len(got.Runs) != 3 || out.String() != fmt.Sprintf("{\"sha256\":\"%x\"}\n", sha256.Sum256(data)) {
		t.Fatal("audit report", err)
	}
	for _, r := range got.Runs {
		if r.Halted || len(r.Flattened) != 0 || len(r.Peak) == 0 || r.Dust != 0 {
			t.Fatal("audit failed to continue after breach", r)
		}
	}
}
