//go:build linux

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gelt/internal/money"
)

func rollFixtureDir(t *testing.T, kind string) string {
	t.Helper()
	dir := privateReplayDir(t)
	var names []string
	for _, day := range []int{7, 10, 11, 12, 13, 14, 18, 19, 20} {
		if kind == "gap" && day == 13 {
			continue
		}
		date := fmt.Sprintf("2025-02-%02d", day)
		stamp := date + "T00:00:00Z"
		record := chainRecord{Date: date, Feed: "indicative"}
		for _, root := range []string{"IBIT", "QQQ", "SPY"} {
			add := func(expiry, bid string) {
				prefix := root + expiry + "C"
				record.Quotes = append(record.Quotes, chainQuote{prefix + "00100000", bid, "2.05", stamp},
					chainQuote{prefix + "00105000", "1", "1.05", stamp})
			}
			if day <= 19 {
				bid := "2"
				if day == 19 && root == "SPY" {
					bid = "1.9"
				}
				add("250221", bid)
			}
			if day >= 19 {
				add("250307", "2")
			}
		}
		if day == 20 {
			switch kind {
			case "order":
				record.Quotes[0], record.Quotes[1] = record.Quotes[1], record.Quotes[0]
			case "crossed":
				record.Quotes[0].Bid = "3"
			case "timestamp":
				record.Quotes[0].Timestamp = date + "T00:00:01Z"
			case "price":
				record.Quotes[0].Ask = "2e1"
			case "zero":
				record.Quotes[0].Bid = "0"
			}
		}
		data, err := json.Marshal(record)
		if err != nil {
			t.Fatal(err)
		}
		name := fmt.Sprintf("%x.json", sha256.Sum256(data))
		names = append(names, name)
		if kind == "digest" && day == 20 {
			data = append(data, ' ')
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if kind == "reversed" {
		names[0], names[1] = names[1], names[0]
	}
	if kind == "duplicate" {
		names[0] = names[1]
	}
	list, err := json.Marshal(names)
	if err != nil {
		t.Fatal(err)
	}
	manifest := fmt.Sprintf(`{"synthetic":true,"close_dte":2,"fee_per_leg_contract":"0.655","max_move_usd_per_share":"0.6572","max_zero_bid_ratio":"0","max_wide_spread_ratio":"0","snapshots":%s}`, list)
	switch kind {
	case "duplicate key":
		manifest = strings.Replace(manifest, `"close_dte"`, `"close_dte":1,"close_dte"`, 1)
	case "alias":
		manifest = strings.Replace(manifest, "close_dte", "Close_DTE", 1)
	case "unknown":
		manifest = strings.Replace(manifest, "{", `{"other":1,`, 1)
	case "synthetic":
		manifest = strings.Replace(manifest, "true", "false", 1)
	case "dte":
		manifest = strings.Replace(manifest, `"close_dte":2`, `"close_dte":1`, 1)
	case "bound":
		manifest = strings.Replace(manifest, "0.6572", "0.6571999999999999", 1)
	case "fee":
		manifest = strings.Replace(manifest, "0.655", "6.55e-1", 1)
	case "symlink":
		file := filepath.Join(dir, names[0])
		moved := filepath.Join(privateReplayDir(t), "link-target.json")
		if err := os.Rename(file, moved); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(moved, file); err != nil {
			t.Fatal(err)
		}
	case "extra":
		if err := os.WriteFile(filepath.Join(dir, "extra.json"), list, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "roll.json"), []byte(manifest), 0600); err != nil {
		t.Fatal(err)
	}
	if kind == "directory link" {
		link := filepath.Join(privateReplayDir(t), "linked")
		if err := os.Symlink(dir, link); err != nil {
			t.Fatal(err)
		}
		return link
	}
	return dir
}

func TestRollViabilityCLI(t *testing.T) {
	dir := rollFixtureDir(t, "")
	args := []string{"--snapshots-dir", dir}
	raw := runOperatorCLI(t, 0, rollViabilityOp, "--snapshots-dir", dir)
	var wire struct {
		Limits struct {
			Fee money.WireDecimal `json:"fee_per_leg_contract"`
		} `json:"limits"`
		Roots []struct {
			Friction money.WireDecimal `json:"friction_usd_per_share"`
			Cycles   []struct {
				Credit money.WireDecimal `json:"exit_credit"`
			} `json:"cycles"`
			Stress []struct {
				Move money.WireDecimal `json:"required_move_usd_per_share"`
			} `json:"fee_stress"`
		} `json:"roots"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil || wire.Limits.Fee.String() != "0.655" ||
		len(wire.Roots) != 3 || wire.Roots[2].Friction.String() != "0.5" || len(wire.Roots[2].Cycles) != 2 ||
		wire.Roots[2].Cycles[0].Credit.String() != "0.85" || len(wire.Roots[2].Stress) != 3 ||
		wire.Roots[2].Stress[2].Move.String() != "0.6572" {
		t.Fatal("invalid decimal wire format", err)
	}
	var r rollViabilityReport
	if err := json.Unmarshal(raw, &r); err != nil || !r.Synthetic || !r.Viable || !r.Tier3Locked || r.Route != "ROUTE_SHADOW_ONLY" ||
		r.OptionsLiveUnlockUSD != "2500.00" || r.Qualification != "NOT_QUALIFIED" || r.Sessions != 9 || len(r.Roots) != 3 ||
		r.Roots[0].Root != "IBIT" || r.Roots[1].Root != "QQQ" || r.Roots[2].Root != "SPY" ||
		r.Roots[0].Stress[2].Move.String() != "0.4572" || r.Roots[2].Stress[2].Move.String() != "0.6572" {
		t.Fatal(err, string(raw))
	}
	var out bytes.Buffer
	if err := optionsRollViability(append(args, "--format", "json"), &out); err != nil || !bytes.Equal(raw, out.Bytes()) {
		t.Fatal(err, out.String())
	}
	out.Reset()
	if err := optionsRollViability(append(args, "--format", "md"), &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"No fills or qualification", "NOT_QUALIFIED", "ROUTE_SHADOW_ONLY", "tier3_locked=true", "options_live_unlock_usd=2500.00", "| 3x | 15.72 | 0.6572 | true |", "2025-02-19 | 2 | 0.85 | 0.2 | 0.2 |"} {
		if !strings.Contains(out.String(), want) {
			t.Fatal(want, out.String())
		}
	}
	for _, extra := range [][]string{{"--format", "csv"}, {"--format", "md", "--format", "json"}, {"--op", "collect-options"}, {"--env-file", "x"}, {"--snapshots-dir", dir}, {"--"}, {"extra"}} {
		out.Reset()
		if optionsRollViability(append(args, extra...), &out) == nil || out.Len() != 0 {
			t.Fatal(extra)
		}
	}
}

func TestRollViabilityCLIFailsClosed(t *testing.T) {
	for _, kind := range []string{"bound", "zero"} {
		var out bytes.Buffer
		var r rollViabilityReport
		if err := optionsRollViability([]string{"--snapshots-dir", rollFixtureDir(t, kind)}, &out); err != nil ||
			json.Unmarshal(out.Bytes(), &r) != nil || r.Viable || !r.Roots[1].Viable || r.Roots[0].Viable != (kind == "bound") ||
			r.Roots[2].Viable != (kind == "zero") {
			t.Fatal(kind, err, out.String())
		}
	}
	for _, kind := range []string{"gap", "order", "crossed", "timestamp", "price", "digest", "reversed", "duplicate", "duplicate key",
		"alias", "unknown", "synthetic", "dte", "fee", "symlink", "directory link", "extra"} {
		t.Run(kind, func(t *testing.T) {
			var out bytes.Buffer
			if optionsRollViability([]string{"--snapshots-dir", rollFixtureDir(t, kind)}, &out) == nil || out.Len() != 0 {
				t.Fatal(out.String())
			}
		})
	}
}
