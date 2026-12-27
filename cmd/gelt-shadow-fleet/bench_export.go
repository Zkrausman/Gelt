package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"gelt/internal/money"
	"gelt/internal/router"
	"gelt/pkg/server"
	"golang.org/x/sys/unix"
)

const (
	benchExportOp = "export-cobalt-bench"
	benchSchema   = "gelt.cobalt.bench.v1"
	benchMaxBytes = 64 << 10
)

type benchExportMetrics struct {
	Net money.WireDecimal `json:"net_pct"`
	DD  money.WireDecimal `json:"max_dd_pct"`
}

type benchExportSummary struct {
	Schema      string                        `json:"schema"`
	Evidence    string                        `json:"evidence"`
	Status      string                        `json:"status"`
	Tier3Locked bool                          `json:"tier3_locked"`
	Route       string                        `json:"route"`
	OwnerFloor  string                        `json:"owner_btc_floor"`
	LeadID      string                        `json:"lead_id,omitempty"`
	Holdout     string                        `json:"holdout_result,omitempty"`
	Scope       string                        `json:"bench_scope"`
	Bench       string                        `json:"bench,omitempty"`
	Comparison  *server.ConjunctionBench      `json:"comparison,omitempty"`
	Results     map[string]benchExportMetrics `json:"results,omitempty"`
}

// Inputs are percentage points. Check the exact bounds before formatting.
// Preserve supplied precision, with at least two places, and refuse values
// that the console could not represent after its own two-place rounding.
func benchPercentage(text string, drawdown bool) (money.WireDecimal, error) {
	var zero money.WireDecimal
	if strings.ContainsAny(text, "eE") {
		return zero, errOperator
	}
	value, err := money.Parse(text)
	if err != nil || value.Cmp(money.Int(-100)) < 0 ||
		drawdown && (value.Sign() < 0 || value.Cmp(money.Int(100)) > 0) {
		return zero, errOperator
	}
	_, fraction, _ := strings.Cut(text, ".")
	wire, err := money.NewWireDecimal(value, max(2, len(fraction)))
	if err != nil {
		return zero, errOperator
	}
	display, err := money.NewWireDecimal(value, 2)
	if err != nil {
		return zero, errOperator
	}
	if _, err := money.ParseWireDecimal(display.String()); err != nil {
		return zero, errOperator
	}
	return wire, nil
}

func parseBenchExport(args []string) (benchExportSummary, string, error) {
	var empty benchExportSummary
	fs := flag.NewFlagSet(benchExportOp, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	rows := [...]string{"lead", "batch17", "batch18", "batch20"}
	values := make(map[string]string)
	register := func(key string) {
		fs.Func(key, "", func(value string) error {
			if value == "" || values[key] != "" {
				return errOperator
			}
			values[key] = value
			return nil
		})
	}
	for _, key := range []string{"op", "evidence", "out", "leaderboard"} {
		register(key)
	}
	for _, row := range rows {
		register(row + "-net")
		register(row + "-dd")
	}
	if fs.Parse(args) != nil || fs.NArg() != 0 || values["out"] == "" ||
		args[len(args)-1] == "--" || values["op"] != benchExportOp ||
		(values["evidence"] != "synthetic" && values["evidence"] != "published") {
		return empty, "", errOperator
	}

	summary := benchExportSummary{
		Schema: benchSchema, Evidence: values["evidence"], Status: "NOT_QUALIFIED",
		Tier3Locked: true, Route: router.ShadowOnly, OwnerFloor: router.OwnerBTCFloor,
		Scope: "Train+Val only",
	}
	if source := values["leaderboard"]; source != "" {
		if len(values) != 4 {
			return empty, "", errOperator
		}
		// Reject restricted paths before the console reader touches the file.
		root, err := barbellRoot(source)
		if err != nil {
			return empty, "", errOperator
		}
		defer func() { _ = root.Close() }()
		summary.Schema = "gelt.cobalt.conjunction-bench.v1"
		summary.Comparison = server.ReadConjunctionBench(source)
		if summary.Comparison == nil {
			return empty, "", errOperator
		}
		return summary, values["out"], nil
	}
	if len(values) != 3+2*len(rows) {
		return empty, "", errOperator
	}
	summary.LeadID, summary.Holdout, summary.Bench = "f8dc7ebc", "FAIL", "volcap + lowvol"
	summary.Results = make(map[string]benchExportMetrics, len(rows))
	for _, row := range rows {
		net, err := benchPercentage(values[row+"-net"], false)
		if err != nil {
			return empty, "", errOperator
		}
		dd, err := benchPercentage(values[row+"-dd"], true)
		if err != nil {
			return empty, "", errOperator
		}
		summary.Results[row] = benchExportMetrics{Net: net, DD: dd}
	}
	return summary, values["out"], nil
}

// Use the same private-root walk as barbell replay. A new publication must
// never overwrite a journal, a previous export or an object planted mid-write.
func publishBenchExport(path string, data []byte) error {
	if len(data) == 0 || len(data) > benchMaxBytes {
		return errOperator
	}
	for _, part := range strings.Split(path, "/") {
		if strings.EqualFold(part, ".gelt-brk150-paper") {
			return errOperator
		}
	}
	root, err := barbellRoot(path)
	if err != nil {
		return errOperator
	}
	defer func() { _ = root.Close() }()
	name := filepath.Base(path)
	if _, err := root.Lstat(name); !errors.Is(err, os.ErrNotExist) {
		return errOperator
	}
	dir, err := root.Open(".")
	if err != nil {
		return errOperator
	}
	defer func() { _ = dir.Close() }()

	tmp := ".bench-" + rand.Text()
	file, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL|unix.O_NOFOLLOW, 0600)
	if err != nil {
		return errOperator
	}
	defer func() {
		if tmp != "" {
			_ = root.Remove(tmp)
		}
	}()
	if err = file.Chmod(0600); err == nil {
		_, err = file.Write(data)
	}
	if err == nil {
		err = file.Sync()
	}
	opened, statErr := file.Stat()
	if closeErr := file.Close(); err != nil || statErr != nil || closeErr != nil {
		return errOperator
	}

	// Recheck the path, the open parent descriptor and the staged file
	// immediately before the atomic no-replace rename.
	current, err := barbellRoot(path)
	if err != nil {
		return errOperator
	}
	defer func() { _ = current.Close() }()
	before, e1 := dir.Stat()
	after, e2 := current.Stat(".")
	staged, e3 := root.Lstat(tmp)
	if e1 != nil || e2 != nil || e3 != nil || !os.SameFile(before, after) ||
		!os.SameFile(opened, staged) || staged.Mode() != 0600 || staged.Size() != int64(len(data)) {
		return errOperator
	}
	if check, err := readPrivate(root, tmp, benchMaxBytes); err != nil || !bytes.Equal(check, data) {
		return errOperator
	}
	if err := commitForward(dir, tmp, name, true); err != nil {
		return errOperator
	}
	tmp = ""
	if err := dir.Sync(); err != nil {
		return errOperator
	}
	return nil
}

func exportCobaltBench(args []string, out io.Writer) error {
	summary, path, err := parseBenchExport(args)
	if err != nil {
		return errOperator
	}
	data, err := json.Marshal(summary)
	if err != nil {
		return errOperator
	}
	data = append(data, '\n')
	if err := publishBenchExport(path, data); err != nil {
		return errOperator
	}
	receipt := struct {
		Schema      string `json:"schema"`
		SHA256      string `json:"sha256"`
		Evidence    string `json:"evidence"`
		Status      string `json:"status"`
		Tier3Locked bool   `json:"tier3_locked"`
		Route       string `json:"route"`
	}{summary.Schema, fmt.Sprintf("%x", sha256.Sum256(data)), summary.Evidence,
		summary.Status, summary.Tier3Locked, summary.Route}
	if err := json.NewEncoder(out).Encode(receipt); err != nil {
		return errOperator
	}
	return nil
}
