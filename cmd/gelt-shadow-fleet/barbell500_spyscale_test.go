package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestSPYScaleBenchIsolation(t *testing.T) {
	const dir = "manifests/candidates/qualification/"
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	for name, pin := range map[string]string{
		"barbell500-225-225":                "f8dc7ebcc28402ba84a7468745372b15ec39246bcbeff9ec971165ea3b401069",
		"barbell500-volcap-lowvol":          "0e1af1ad0391172aca2b0b14c32a26afb8a0bde81dd4b69a5d53b1b338cb403f",
		"barbell500-volcap-lowvol-spyscale": spyScalePin,
	} {
		raw, err := root.ReadFile(name + ".json")
		if err != nil || fmt.Sprintf("%x", sha256.Sum256(raw)) != pin {
			t.Fatal("manifest drift", name, err)
		}
	}
	var doc struct {
		Candidate, Status, Route string
		Tier3Locked              bool   `json:"tier3_locked"`
		Reference                string `json:"reference_sha256"`
	}
	if json.Unmarshal([]byte(spyScaleManifest), &doc) != nil || doc.Candidate != "barbell500-volcap-lowvol-spyscale" ||
		doc.Route != "ROUTE_SHADOW_ONLY" || !doc.Tier3Locked || doc.Status != "NOT_QUALIFIED" ||
		doc.Reference != "f9d2480892af1e078732d9f21a55bc9be4e3ac63840a720924fbca90c95536eb" {
		t.Fatal("invalid frozen bench")
	}

	out := filepath.Join(collectorScratch(t), "audit.json")
	args := []string{"-op", barbellBenchOp, "-etf-tape", weekendTape(t, false), "-crypto-tape", weekendTape(t, true), "-out", out}
	for _, extra := range [][]string{
		{"-variant", "unknown"}, {"--variant="}, {"-variant", "spyscale", "--variant=spyscale"},
		{"-variant", "spyscale", "-cap", "450"}, {"-variant", "spyscale", "-manifest", "unused"},
	} {
		var receipt bytes.Buffer
		if err := replayBarbellBench(append(slices.Clone(args), extra...), &receipt); err != errOperator || receipt.Len() != 0 {
			t.Fatal("unexpected override", extra)
		}
	}
	var receipt bytes.Buffer
	if err := replayBarbellBench(append(args, "-variant", "spyscale"), &receipt); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Clean(out))
	var report barbellBenchReport
	if err != nil || json.Unmarshal(data, &report) != nil || report.EnforceBreaker ||
		report.ManifestSHA256 != spyScalePin || report.Candidate != doc.Candidate || len(report.Runs) != 3 ||
		receipt.String() != fmt.Sprintf("{\"sha256\":\"%x\"}\n", sha256.Sum256(data)) {
		t.Fatal("invalid scaled audit", err)
	}
}
