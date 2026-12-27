package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func benchExportArgs(path string) []string {
	return []string{"-op", "export-cobalt-bench", "-evidence", "synthetic",
		"-lead-net", "-100", "-lead-dd", "100",
		"-batch17-net", "0.000000000000000001", "-batch17-dd", "0",
		"-batch18-net", "9007199254740993.25", "-batch18-dd", "12.345",
		"-batch20-net", "-1.20", "-batch20-dd", "99.999999999999999999",
		"-out", path}
}

func exportTestDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp(t.TempDir(), "private-")
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func refuseBench(t *testing.T, args []string) {
	t.Helper()
	var receipt bytes.Buffer
	if err := replayBarbellBench(args, &receipt); err != errOperator || receipt.Len() != 0 {
		t.Fatalf("expected sanitized failure, got %v and %q", err, receipt.String())
	}
}

func TestBenchExportBytes(t *testing.T) {
	dir := exportTestDir(t)
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	var original []byte
	for i, evidence := range []string{"synthetic", "synthetic", "published"} {
		name := fmt.Sprintf("summary%d.json", i)
		path := filepath.Join(dir, name)
		args := benchExportArgs(path)
		args[3] = evidence
		if i == 1 {
			// Same flags in reverse order and with alternate accepted syntax.
			var inline []string
			for j := len(args) - 2; j >= 0; j -= 2 {
				inline = append(inline, "-"+args[j]+"="+args[j+1])
			}
			args = inline
		}
		var out bytes.Buffer
		if !barbellBenchRequested(args) || replayBarbellBench(args, &out) != nil {
			t.Fatal("valid export refused")
		}
		data, err := readPrivate(root, name, 64<<10)
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			original = data
		} else if i == 1 && !bytes.Equal(data, original) {
			t.Fatal("path or flag order influenced summary")
		}
		var summary struct {
			Schema   string                       `json:"schema"`
			Evidence string                       `json:"evidence"`
			Status   string                       `json:"status"`
			Locked   bool                         `json:"tier3_locked"`
			Route    string                       `json:"route"`
			Floor    string                       `json:"owner_btc_floor"`
			LeadID   string                       `json:"lead_id"`
			Holdout  string                       `json:"holdout_result"`
			Scope    string                       `json:"bench_scope"`
			Bench    string                       `json:"bench"`
			Results  map[string]map[string]string `json:"results"`
		}
		d := json.NewDecoder(bytes.NewReader(data))
		d.DisallowUnknownFields()
		if d.Decode(&summary) != nil || !json.Valid(data) || summary.Schema != "gelt.cobalt.bench.v1" ||
			summary.Evidence != evidence || summary.Status != "NOT_QUALIFIED" || !summary.Locked ||
			summary.Route != "ROUTE_SHADOW_ONLY" || summary.Floor != "0.000207247" ||
			summary.LeadID != "f8dc7ebc" || summary.Holdout != "FAIL" ||
			summary.Scope != "Train+Val only" || summary.Bench != "volcap + lowvol" || len(summary.Results) != 4 {
			t.Fatal("incorrect export schema, provenance or policy")
		}
		for key, want := range map[string][2]string{
			"lead": {"-100.00", "100.00"}, "batch17": {"0.000000000000000001", "0.00"},
			"batch18": {"9007199254740993.25", "12.345"}, "batch20": {"-1.20", "99.999999999999999999"},
		} {
			got := summary.Results[key]
			if len(got) != 2 || got["net_pct"] != want[0] || got["max_dd_pct"] != want[1] {
				t.Errorf("%s lost precision: %v", key, got)
			}
		}
		var receipt map[string]any
		if json.Unmarshal(out.Bytes(), &receipt) != nil || len(receipt) != 6 ||
			receipt["sha256"] != fmt.Sprintf("%x", sha256.Sum256(data)) ||
			receipt["status"] != summary.Status || receipt["schema"] != summary.Schema ||
			receipt["tier3_locked"] != true || receipt["evidence"] != evidence ||
			receipt["route"] != summary.Route || strings.Contains(out.String(), dir) {
			t.Fatal("wrong receipt or private path disclosed")
		}
	}
}

func TestBenchExportStrictFlags(t *testing.T) {
	dir := exportTestDir(t)
	args := benchExportArgs(filepath.Join(dir, "bench.json"))
	for j := 0; j < len(args); j += 2 {
		refuseBench(t, slices.Delete(slices.Clone(args), j, j+2))
		refuseBench(t, append(slices.Clone(args), args[j], args[j+1]))
		bad := slices.Clone(args)
		bad[j+1] = ""
		refuseBench(t, bad)
	}
	for _, extra := range [][]string{
		{"--"}, {"unexpected"}, {"-op", barbellBenchOp}, {"--op=status"}, {"-variant", "spyscale"},
		{"-tier3_locked=false"}, {"-lowvol"}, {"-mode", "replay"}, {"-spine"}, {"-env-file", "secret"},
		{"-lead-net=1"}, {"-enforce-breaker"}, {"-evidence=published"}, {"-unknown"},
	} {
		for _, mixed := range [][]string{append(slices.Clone(args), extra...), append(slices.Clone(extra), args...)} {
			if !barbellBenchRequested(mixed) {
				t.Fatal("export not dispatched to strict parser")
			}
			refuseBench(t, mixed)
		}
	}
	for _, evidence := range []string{"live", "Synthetic", "published ", "unverified"} {
		bad := slices.Clone(args)
		bad[3] = evidence
		refuseBench(t, bad)
	}
	for j := 4; j < len(args)-2; j += 2 {
		invalid := []string{"0e0", "1E-3", "1/2", "+1", "NaN", "Inf", "01", ".1", "1.", " 1", "0x1",
			"1\n", "0.0000000000000000001", strings.Repeat("9", 126), strings.Repeat("9", 4097)}
		if strings.HasSuffix(args[j], "-dd") {
			invalid = append(invalid, "-0.00001", "100.00001")
		} else {
			invalid = append(invalid, "-100.00001")
		}
		for _, input := range invalid {
			bad := slices.Clone(args)
			bad[j+1] = input
			refuseBench(t, bad)
		}
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatal("invalid flags left files behind")
	}
}

func TestBenchExportPrivateDestination(t *testing.T) {
	dir := exportTestDir(t)
	dest := filepath.Join(dir, "summary.json")
	for _, path := range []string{"relative.json", dir + "/./a.json", dir + "/x/../a.json",
		filepath.Join(dir, "no-extension"), filepath.Join(dir, ".hidden.json"), filepath.Join(dir, "missing", "a.json")} {
		refuseBench(t, benchExportArgs(path))
	}
	for _, mode := range []os.FileMode{0755, 0710, 0770} {
		unsafe := exportTestDir(t)
		if err := os.Chmod(unsafe, mode); err != nil {
			t.Fatal(err)
		}
		refuseBench(t, benchExportArgs(filepath.Join(unsafe, "bench.json")))
	}
	alias := filepath.Join(exportTestDir(t), "alias")
	if err := os.Symlink(dir, alias); err != nil {
		t.Fatal(err)
	}
	refuseBench(t, benchExportArgs(filepath.Join(alias, "x.json")))
	if err := os.WriteFile(dest, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	refuseBench(t, benchExportArgs(dest))
	for name, link := range map[string]func(string, string) error{"soft.json": os.Symlink, "hard.json": os.Link} {
		path := filepath.Join(dir, name)
		if err := link(dest, path); err != nil {
			t.Fatal(err)
		}
		refuseBench(t, benchExportArgs(path))
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	if got, err := root.ReadFile("summary.json"); err != nil || string(got) != "keep" {
		t.Fatal("existing destination modified")
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 3 {
		t.Fatal("unexpected file or staging leak")
	}
}

func TestBenchExportNoReplace(t *testing.T) {
	dir := exportTestDir(t)
	path := filepath.Join(dir, "result.json")
	start := make(chan struct{})
	results := make(chan string, 2)
	for range 2 {
		go func() {
			<-start
			var out bytes.Buffer
			err := replayBarbellBench(benchExportArgs(path), &out)
			switch {
			case err == nil && out.Len() > 0:
				results <- "published"
			case err == errOperator && out.Len() == 0:
				results <- "refused"
			default:
				results <- "inconsistent"
			}
		}()
	}
	close(start)
	got := []string{<-results, <-results}
	slices.Sort(got)
	if !slices.Equal(got, []string{"published", "refused"}) {
		t.Fatalf("concurrent results: %v", got)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 || entries[0].Name() != "result.json" {
		t.Fatal("incomplete or leaked publication")
	}
}

// Leave the historical aggregate intact except for reranking it below
// two invented 120d InvVol scores. No market tapes or account reads.
func conjunctionInput(t *testing.T) []byte {
	t.Helper()
	raw, err := os.ReadFile("../../docs/research/barbell500-unified-trainval-leaderboard.json")
	if err != nil {
		t.Fatal(err)
	}
	type object = map[string]any
	var board object
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if err := d.Decode(&board); err != nil {
		t.Fatal(err)
	}
	rows := board["rows"].([]any)
	for _, value := range rows {
		for _, s := range value.(object)["venues"].(object) {
			score := s.(object)
			rank, err := score["rank"].(json.Number).Int64()
			if err != nil {
				t.Fatal(err)
			}
			score["rank"] = rank + 2
		}
	}
	for i := range 8 {
		crypto := []string{"signedvar_volcap_55_20", "signedvar_55_20"}[i%2]
		etf := []string{"macro6_120d", "macro6_lowvol_60"}[i/4]
		allocator := []string{"invvol", "fixed_25bp"}[i/2%2]
		candidate := fmt.Sprintf("invented-%d", i)
		venues := object{}
		for _, venue := range []string{"coinbase", "alpaca"} {
			rank, net, dd := 16+i, fmt.Sprint(7-i), "0"
			if i < 2 {
				rank = i + 1
				if venue == "alpaca" {
					rank = 3 - rank
				}
				net = []string{"331/3", "329/3"}[rank-1]
				dd = []string{"19/3", "20/3"}[rank-1]
			}
			run := object{"net_return_pct": net, "max_dd_pct": dd, "breaker_trips": 0, "hard": 0, "peak": 0}
			venues[venue] = object{"cost_profile": "batch23_etf_5_5_crypto_25_25_bp", "evaluation": "EVALUATED",
				"report_sha256": strings.Repeat("a", 64), "rank": rank, "runs": object{"1x": run, "2x": run, "3x": run}}
		}
		row := object{"candidate": candidate, "manifest": candidate + ".json", "manifest_sha256": strings.Repeat("b", 64),
			"etf_variant": etf, "crypto_variant": crypto, "allocator": allocator, "enforce_breaker": true, "venues": venues}
		if i < 2 {
			rows = slices.Insert(rows, i, any(row))
		} else {
			rows = append(rows, row)
		}
	}
	board["rows"] = rows
	board["evaluator_sha256"] = strings.Repeat("c", 64)
	raw, err = json.Marshal(board)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestBenchExportConjunction(t *testing.T) {
	dir := exportTestDir(t)
	src, dest := filepath.Join(dir, "input.json"), filepath.Join(dir, "result.json")
	args := []string{"-op", benchExportOp, "-leaderboard", src, "-evidence", "synthetic", "-out", dest}
	valid := conjunctionInput(t)
	write := func(raw []byte) {
		t.Helper()
		if err := os.WriteFile(src, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(valid)
	for i := 0; i+1 < len(args); i += 2 {
		refuseBench(t, slices.Delete(slices.Clone(args), i, i+2))
		refuseBench(t, append(slices.Clone(args), args[i:i+2]...))
	}
	// Only temporary copies of the invented comparison. These names
	// exercise barbellRoot's lexical exclusions before any file read.
	if err := os.Mkdir(filepath.Join(dir, "gelt-datalake"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"SEALED-HOLDOUT-fixture.json", "sealed-holdout-fixture.json", "gelt-datalake/fixture.json", ".hidden.json", "fixture.txt"} {
		bad := slices.Clone(args)
		bad[3] = filepath.Join(dir, name)
		if err := os.WriteFile(bad[3], valid, 0600); err != nil {
			t.Fatal(err)
		}
		refuseBench(t, bad)
	}
	refuseBench(t, append(slices.Clone(args), "-lead-net", "1"))
	refuseBench(t, append(benchExportArgs(dest), "-leaderboard", src))
	for _, mode := range []os.FileMode{0400, 0640, 0644} {
		if err := os.Chmod(src, mode); err != nil {
			t.Fatal(err)
		}
		refuseBench(t, args)
	}
	if err := os.Chmod(src, 0600); err != nil {
		t.Fatal(err)
	}
	for _, pair := range [][2]string{
		{`"enforce_breaker":true`, `"enforce_breaker":false`},
		{`"tier3_locked":true`, `"tier3_locked":false`},
		{`"rank":1,`, `"rank":2,`},
		{"331/3", "1/0"},
		{"signedvar_volcap_55_20", "volcap_55_20"},
	} {
		bad := bytes.Replace(valid, []byte(pair[0]), []byte(pair[1]), 1)
		if bytes.Equal(bad, valid) {
			t.Fatalf("mutation missed %q", pair[0])
		}
		write(bad)
		refuseBench(t, args)
	}
	// A valid board led by signed variance must never be called a conjunction leader.
	write([]byte(strings.NewReplacer(`"signedvar_volcap_55_20"`, `"signedvar_55_20"`,
		`"signedvar_55_20"`, `"signedvar_volcap_55_20"`).Replace(string(valid))))
	refuseBench(t, args)
	write(valid)
	var out bytes.Buffer
	if !barbellBenchRequested(args) || replayBarbellBench(args, &out) != nil {
		t.Fatal("valid comparison refused")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	data, err := readPrivate(root, "result.json", benchMaxBytes)
	if err != nil {
		t.Fatal(err)
	}
	var summary benchExportSummary
	if json.Unmarshal(data, &summary) != nil || summary.Schema != "gelt.cobalt.conjunction-bench.v1" ||
		summary.Evidence != "synthetic" || summary.Status != "NOT_QUALIFIED" || !summary.Tier3Locked ||
		summary.Route != "ROUTE_SHADOW_ONLY" || summary.OwnerFloor != "0.000207247" || summary.Scope != "Train+Val only" ||
		summary.Comparison == nil || summary.Results != nil || summary.Holdout != "" || summary.LeadID != "" {
		t.Fatal("wrong comparison envelope")
	}
	c := summary.Comparison
	if c.Leader != "coinbase" || c.ETF != "macro6_120d" || c.Allocator != "invvol" || c.Tier != "2x" || len(c.Venues) != 2 {
		t.Fatal("wrong control selection")
	}
	cb, ap := c.Venues["coinbase"], c.Venues["alpaca"]
	if len(cb) != 3 || len(ap) != 3 || cb["conjunction"].Rank != 1 || ap["conjunction"].Rank != 2 ||
		cb["signedvar"].Rank != 2 || ap["signedvar"].Rank != 1 || cb["volcap"].Rank != 3 || ap["volcap"].Rank != 3 ||
		cb["conjunction"].Net.String() != "110.333333333333333333" || cb["signedvar"].DD.String() != "6.666666666666666667" ||
		cb["signedvar"].NetDelta.String() != "0.666666666666666667" || ap["signedvar"].NetDelta.String() != "-0.666666666666666667" ||
		cb["signedvar"].DDDelta.String() != "-0.333333333333333333" || cb["conjunction"].DDDelta.String() != "0.000000000000000000" ||
		cb["volcap"].NetDelta.String() != "4.043369492908148679" {
		t.Fatalf("incorrect exact comparison: %s", data)
	}
	if !strings.Contains(out.String(), fmt.Sprintf("%x", sha256.Sum256(data))) || strings.Contains(out.String(), dir) ||
		bytes.ContainsAny(data, "/") || bytes.Contains(data, []byte("invented")) {
		t.Fatal("invalid receipt, raw ratio or private data")
	}
	refuseBench(t, args)
}
