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
)

func readTrendFixture(t *testing.T, path string) []byte {
	t.Helper()
	root, err := etfPrivateRoot(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	data, err := readPrivate(root, filepath.Base(path), snapshotLimit)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestOptionsCalibrationTrendCLI(t *testing.T) {
	dir, dest := privateReplayDir(t), privateReplayDir(t)
	writeReplayDay(t, dir, 14, "00:00:00")
	writeReplayDay(t, dir, 15, "00:00:00")
	path, md := filepath.Join(dest, "trend.json"), filepath.Join(dest, "trend.md")
	args := []string{"--snapshots-dir", dir}
	raw := runOperatorCLI(t, 0, calibrationTrendOp, "--snapshots-dir", dir, "--out", path, "--md", md)
	var r calibrationTrendReport
	if err := json.Unmarshal(raw, &r); err != nil || r.Schema != "gelt.options.calibration-trend.v1" ||
		!r.Tier3Locked || r.Route != "ROUTE_SHADOW_ONLY" || r.OptionsLiveUnlockUSD != "2500.00" ||
		r.Qualification != "NOT_QUALIFIED" || r.Feed != "indicative" || r.ContractTermsStatus != "UNVERIFIED_CONTRACT_TERMS" ||
		r.CloseDTE != 2 || r.Window != 5 || len(r.Sessions) != 2 || r.Sessions[0].Date != "2025-02-06" ||
		r.Sessions[1].Date != "2025-02-07" {
		t.Fatal(err, string(raw))
	}
	row := r.Sessions[1].Rows[6]
	if row.Session.ShadowViable || row.Rolling.Samples != 4 || !row.Rolling.ShadowViable ||
		row.Rolling.MinimumMove.String() != "0.574000000000000000" ||
		row.Rolling.MovePctDebit.String() != "23.201293451899757478" ||
		row.Session.MovePctDebit != nil || row.Rolling.EntryDebit.String() != "2.474000000000000000" {
		t.Fatal(row)
	}
	if !bytes.Equal(readTrendFixture(t, path), raw) {
		t.Fatal("JSON differs")
	}
	table := readTrendFixture(t, md)
	if !bytes.Contains(table, []byte("0.574000000000000000 | 23.201293451899757478 | true")) ||
		!bytes.Contains(table, []byte("No executable quotes or fills")) {
		t.Fatal(string(table))
	}
	var out bytes.Buffer
	if err := optionsCalibrationTrend(args, &out); err != nil || !bytes.Equal(out.Bytes(), raw) {
		t.Fatal("unstable", err)
	}
	for _, extra := range [][]string{{"--out", path}, {"--md", md}, {"--out", filepath.Join(dir, "report.json")},
		{"--close-dte", "1"}, {"--close-dte", "45"}, {"--op", "collect-options"}, {"--env-file", "unused"},
		{"--snapshots-dir", dir}, {"--"}, {"extra"}} {
		out.Reset()
		if optionsCalibrationTrend(append(args, extra...), &out) == nil || out.Len() != 0 {
			t.Fatal(extra)
		}
	}
}

func TestOptionsCalibrationTrendClock(t *testing.T) {
	dir := privateReplayDir(t)
	a := writeReplayDay(t, dir, 15, "14:00:00")
	b := writeReplayDay(t, dir, 14, "14:00:00")
	for _, stamp := range []string{"14:15:00", "14:15:00.000000001", "13:59:59"} {
		clock := observationFile(t, filepath.Base(a)+"=2025-02-06T"+stamp+"Z\n"+filepath.Base(b)+"=2025-02-07T14:00:00Z\n")
		var out bytes.Buffer
		err := optionsCalibrationTrend([]string{"--snapshots-dir", dir, "--observed-at-file", clock, "--close-dte", "14"}, &out)
		if stamp != "14:15:00" {
			if err == nil || out.Len() != 0 {
				t.Fatal(stamp)
			}
			continue
		}
		var r calibrationTrendReport
		if err != nil || json.Unmarshal(out.Bytes(), &r) != nil || r.Sessions[0].Rows[6].Session.Samples != 2 ||
			r.Sessions[1].Rows[6].Session.Samples != 0 {
			t.Fatal(err, out.String())
		}
	}
}

func TestOptionsCalibrationTrendRejectFixtures(t *testing.T) {
	for _, kind := range []string{"symbol order", "duplicate symbol", "duplicate day", "bad decimal", "crossed", "zero ask", "unknown", "hash", "link", "directory link"} {
		t.Run(kind, func(t *testing.T) {
			dir := privateReplayDir(t)
			first := writeReplayDay(t, dir, 15, "00:00:00")
			writeReplayDay(t, dir, 14, "00:00:00")
			data := readTrendFixture(t, first)
			var record chainRecord
			if err := json.Unmarshal(data, &record); err != nil {
				t.Fatal(err)
			}
			q := record.Quotes
			switch kind {
			case "symbol order":
				q[0], q[1] = q[1], q[0]
			case "duplicate symbol":
				q[1] = q[0]
			case "bad decimal":
				q[0].Bid = "3e0"
			case "crossed":
				q[0].Bid = "4"
			case "zero ask":
				q[0].Bid, q[0].Ask = "0", "0"
			case "unknown":
				q[0].Symbol = strings.Replace(q[0].Symbol, "SPY", "ABC", 1)
			default:
				q[0].Bid = "2.9"
			}
			raw, err := json.Marshal(record)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, fmt.Sprintf("%x.json", sha256.Sum256(raw)))
			if kind != "duplicate day" && kind != "directory link" {
				if err := os.Remove(first); err != nil {
					t.Fatal(err)
				}
			}
			switch kind {
			case "directory link":
				link := filepath.Join(privateReplayDir(t), "link")
				err = os.Symlink(dir, link)
				dir = link
			case "link":
				target := writeReplayDay(t, privateReplayDir(t), 15, "00:00:00")
				err = os.Symlink(target, first)
			case "hash":
				err = os.WriteFile(first, raw, 0600)
			default:
				err = os.WriteFile(path, raw, 0600)
			}
			if err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			if optionsCalibrationTrend([]string{"--snapshots-dir", dir}, &out) == nil || out.Len() != 0 {
				t.Fatal("accepted invalid input")
			}
		})
	}
}
