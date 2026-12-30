package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gelt/pkg/macro"
)

const surveyJSON = `{"schema":"gelt.sloos.vintage.v1","cutoff_utc":"2025-09-11T00:00:00Z","holdout_materialized":false,"releases":[
{"obs_date":"2020-03-31","known_at_utc":"2020-05-01T18:00:00Z","release_kind":"initial","respondents":20,"tightened":4,"eased":2,"stronger":1,"weaker":3},
{"obs_date":"2020-06-30","known_at_utc":"2020-08-01T18:00:00Z","release_kind":"initial","respondents":20,"tightened":3,"eased":2,"stronger":1,"weaker":3},
{"obs_date":"2020-09-30","known_at_utc":"2020-11-01T18:00:00Z","release_kind":"initial","respondents":20,"tightened":4,"eased":2,"stronger":1,"weaker":3},
{"obs_date":"2021-03-31","known_at_utc":"2021-05-01T18:00:00Z","release_kind":"initial","respondents":20,"tightened":4,"eased":2,"stronger":1,"weaker":2},
{"obs_date":"2021-12-31","known_at_utc":"2022-02-01T18:00:00Z","release_kind":"initial","respondents":3,"tightened":2,"eased":1,"stronger":0,"weaker":1}]}`

func compositeJSON() string {
	return `{"sloos":` + surveyJSON + `,"vintage":` + strings.ReplaceAll(vintageJSON, "2024-", "2020-") + "}"
}

func TestCompositeVintageCLI(t *testing.T) {
	path := vintageFile(t)
	raw := compositeJSON()
	check(t, os.WriteFile(path, []byte(raw), 0600))
	var first string
	for range 2 {
		var out bytes.Buffer
		check(t, compositeVintageCLI([]string{compositeVintageFlag, path}, &out))
		var got macro.CompositeVintage
		check(t, json.Unmarshal(out.Bytes(), &got))
		if got.Schema != "gelt.composite.vintage.v1" || !got.Locked || got.Holdout ||
			got.Status != "NOT_QUALIFIED" || got.Route != "ROUTE_SHADOW_ONLY" ||
			got.Cutoff != macro.VintageCutoff || got.Evidence != "SUPPLIED_UNVERIFIED" ||
			got.SLOOS.Denominators != "UNVERIFIED" || !got.SLOOS.ThresholdMet || !got.ThresholdMet ||
			got.Aligned != 3 || !got.Aligned2022 || len(got.Alignment) != 5 || len(got.SLOOS.Readings) != 5 ||
			got.Alignment[4].NetShare != "-0.2" || got.Alignment[4].CPI != "302.1" ||
			got.Alignment[4].Published != "2020-01-05T20:30:00Z" || got.Alignment[4].Realtime != "2020-02-12" ||
			got.SLOOS.Readings[4].T != "100/3" || got.SLOOS.Readings[4].D != "-100/3" {
			t.Fatal(out.String())
		}
		if bytes.Count(out.Bytes(), []byte("\n")) != 1 || !strings.HasSuffix(out.String(), "\n") ||
			first != "" && out.String() != first {
			t.Fatalf("unstable receipt: %q", out.String())
		}
		first = out.String()
	}
	reject := func(args ...string) {
		t.Helper()
		var out bytes.Buffer
		if compositeVintageCLI(args, &out) == nil || out.Len() != 0 {
			t.Fatalf("unexpected output or success: %q", args)
		}
	}
	reject(compositeVintageFlag)
	reject(compositeVintageFlag, "-")
	reject(compositeVintageFlag, path, "--out", "x")
	reject(vintageFlag, path)
	reject(compositeVintageFlag, filepath.Dir(path))
	alias := path + ".link"
	check(t, os.Symlink(path, alias))
	reject(compositeVintageFlag, alias)
	for _, name := range []string{"SEALED-HOLDOUT-invented.json", "invented-2025-09-11.json"} {
		bad := filepath.Join(filepath.Dir(path), name)
		check(t, os.WriteFile(bad, []byte(raw), 0600))
		reject(compositeVintageFlag, bad)
	}
	for _, bad := range []string{vintageJSON, strings.Replace(raw, "133741", "133742", 1),
		strings.Replace(raw, "2022-02-01T18:00:00Z", macro.VintageCutoff, 1)} {
		check(t, os.WriteFile(path, []byte(bad), 0600))
		reject(compositeVintageFlag, path)
	}
}

func TestCompositeVintageEntryPoint(t *testing.T) {
	path := vintageFile(t)
	raw := compositeJSON()
	check(t, os.WriteFile(path, []byte(raw), 0600))
	var want bytes.Buffer
	check(t, compositeVintageCLI([]string{compositeVintageFlag, path}, &want))
	for _, code := range []int{0, 1} {
		if code == 1 {
			check(t, os.WriteFile(path, []byte(strings.Replace(raw, "133741", "133742", 1)), 0600))
			want.Reset()
		}
		cmd := exec.CommandContext(t.Context(), "/proc/self/exe", "-test.run=^TestManifestEntryPoint$", "--",
			"--verify-composite-vintage", "normalized.json")
		cmd.Dir = filepath.Dir(path)
		cmd.Env = []string{"GELT_TEST_REPLAY=1"}
		var diag bytes.Buffer
		cmd.Stderr = &diag
		out, err := cmd.Output()
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != code || !bytes.Equal(out, want.Bytes()) ||
			(diag.Len() == 0) != (code == 0) {
			t.Fatalf("%v stdout=%q stderr=%q", err, out, diag.String())
		}
	}
}
