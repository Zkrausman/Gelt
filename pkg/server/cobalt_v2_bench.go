package server

import (
	"encoding/json"
	"io"
	"math/big"
	"os"
	"path/filepath"
	"syscall"
	"unicode/utf8"

	"gelt/internal/money"
	"gelt/internal/router"
)

const benchLimit = 64 << 10

// The summary contains only published aggregates. No report discovery, raw
// observations, arbitrary labels or qualification decisions belong here.
type benchView struct {
	Status      string                  `json:"status"`
	Tier3Locked bool                    `json:"tier3_locked"`
	Route       string                  `json:"route"`
	OwnerFloor  string                  `json:"owner_btc_floor"`
	Evidence    string                  `json:"evidence,omitempty"`
	LeadID      string                  `json:"lead_id,omitempty"`
	Holdout     string                  `json:"holdout_result,omitempty"`
	BenchScope  string                  `json:"bench_scope,omitempty"`
	Results     map[string]benchMetrics `json:"results,omitempty"`
}

type benchMetrics struct {
	Net money.WireDecimal `json:"net_pct"`
	DD  money.WireDecimal `json:"max_dd_pct"`
}

// Read only the file selected at startup. Revalidate on each read so that
// replacing or withdrawing a publication cannot leave a stale success view.
func readBench(path string) []byte {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return nil
	}
	root := exportJournal(filepath.Dir(path)).open()
	if root == nil {
		return nil
	}
	defer func() { _ = root.Close() }()
	name := filepath.Base(path)
	info, err := root.Lstat(name)
	if err != nil || !clockPrivate(info, 0600) || info.Size() <= 0 || info.Size() > benchLimit {
		return nil
	}
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	opened, err := f.Stat()
	if err != nil || !clockPrivate(opened, 0600) || !clockUnchanged(info, opened) {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(f, benchLimit+1))
	if err != nil || int64(len(data)) != opened.Size() || !utf8.Valid(data) {
		return nil
	}
	after, err := root.Lstat(name)
	if err != nil || !clockPrivate(after, 0600) || !clockUnchanged(opened, after) {
		return nil
	}
	return data
}

func benchSummary(path string) benchView {
	missing := benchView{
		Status: "UNAVAILABLE", Tier3Locked: true, Route: router.ShadowOnly,
		OwnerFloor: router.OwnerBTCFloor,
	}
	raw := readBench(path)
	var fields map[string]json.RawMessage
	if len(raw) == 0 || !uniquePublication(raw) || json.Unmarshal(raw, &fields) != nil {
		return missing
	}

	// Exact keys and values. A publication cannot change locks or supply
	// arbitrary text, override the historical outcome or promote a bench.
	fixed := map[string]string{
		"schema": "gelt.cobalt.bench.v1", "status": "NOT_QUALIFIED",
		"route": router.ShadowOnly, "owner_btc_floor": router.OwnerBTCFloor,
		"lead_id": "f8dc7ebc", "holdout_result": "FAIL",
		"bench_scope": "Train+Val only", "bench": "volcap + lowvol",
	}
	if len(fields) != len(fixed)+3 || string(fields["tier3_locked"]) != "true" {
		return missing
	}
	for key, expected := range fixed {
		var value string
		if json.Unmarshal(fields[key], &value) != nil || value != expected {
			return missing
		}
	}
	var evidence string
	if json.Unmarshal(fields["evidence"], &evidence) != nil || (evidence != "synthetic" && evidence != "published") {
		return missing
	}
	var rows map[string]json.RawMessage
	if json.Unmarshal(fields["results"], &rows) != nil || len(rows) != 4 {
		return missing
	}
	results := make(map[string]benchMetrics, len(rows))
	for _, key := range []string{"lead", "batch17", "batch18", "batch20"} {
		row, ok := decodeBenchMetrics(rows[key])
		if !ok {
			return missing
		}
		results[key] = row
	}
	view := missing
	view.Status = fixed["status"]
	view.LeadID = fixed["lead_id"]
	view.Holdout = fixed["holdout_result"]
	view.BenchScope = fixed["bench_scope"]
	view.Evidence = evidence
	view.Results = results
	return view
}

// The input uses percentage points, not unit returns. Check exact bounds
// before rounding. An absent metric must never marshal as a zero WireDecimal.
func decodeBenchMetrics(raw []byte) (benchMetrics, bool) {
	var fields map[string]benchmarkMetric
	if json.Unmarshal(raw, &fields) != nil || len(fields) != 2 {
		return benchMetrics{}, false
	}
	net, dd := fields["net_pct"].value, fields["max_dd_pct"].value
	if net == nil || dd == nil || net.Cmp(big.NewRat(-100, 1)) < 0 ||
		dd.Sign() < 0 || dd.Cmp(big.NewRat(100, 1)) > 0 {
		return benchMetrics{}, false
	}
	n, err := money.ParseWireDecimal(net.FloatString(2))
	if err != nil {
		return benchMetrics{}, false
	}
	d, err := money.ParseWireDecimal(dd.FloatString(2))
	return benchMetrics{Net: n, DD: d}, err == nil
}
