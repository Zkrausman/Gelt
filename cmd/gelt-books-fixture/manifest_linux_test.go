package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gelt/internal/books"
	"gelt/pkg/rules"
	"gelt/pkg/shadow"
)

const manifestPath = "testdata/manifest.json"

func replayRow(end time.Time, price int) string {
	stamp := end.Format(time.RFC3339)
	return fmt.Sprintf(`{"end":"%s","known_at":"%s","o":%d,"h":%d,"l":%d,"c":%d,"v":"0.123"}`+"\n", stamp, stamp, price, price+1, price-1, price)
}

// Synthetic BTC/USD hourly OHLCV. The lagged price changes independently
// of the current close, allowing an exit above the original entry.
func fixtureTape() []byte {
	var rows strings.Builder
	for i := 0; i <= 241; i++ {
		p := 50000
		switch i {
		case 1, 24:
			p = 80000
		case 216, 218:
			p = 65000
		case 217:
			p = 68000
		case 240:
			p = 65200
		}
		rows.WriteString(replayRow(start.Add(time.Duration(i)*time.Hour), p))
	}
	return []byte(rows.String())
}

func TestManifestEntryPoint(t *testing.T) {
	if os.Getenv("GELT_TEST_REPLAY") == "1" {
		os.Args = append([]string{"gelt-books-fixture"}, os.Args[3:]...)
		main()
		os.Exit(0)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "tape.jsonl")
	check(t, os.WriteFile(path, fixtureTape(), 0600))
	root, err := os.OpenRoot(dir)
	check(t, err)
	tape, err := root.Open("tape.jsonl")
	check(t, err)
	t.Cleanup(func() { check(t, tape.Close()); check(t, root.Close()) })
	dest := filepath.Join(dir, "receipt")
	runCLI := func(restart int, writeFile bool) []byte {
		cmd := exec.Command("/proc/self/exe", "-test.run=^TestManifestEntryPoint$", "--", "--manifest", manifestPath, "--tape", "/proc/self/fd/3")
		cmd.ExtraFiles = []*os.File{tape}
		if restart >= 0 {
			cmd.Args = append(cmd.Args, "--restart-at", fmt.Sprint(restart))
		}
		if writeFile {
			cmd.Args = append(cmd.Args, "--out", dest)
		}
		cmd.Env = append(os.Environ(), "GELT_TEST_REPLAY=1")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return out
	}
	raw := runCLI(-1, false)
	var r replayResult
	check(t, json.Unmarshal(raw, &r))
	if len(r.Books) != 3 || r.Books[0].Decisions != 0 || r.Books[1].Decisions != 74 || r.Books[2].Decisions != 25 || !r.SyntheticContractOnly || r.Tier3 != "LOCKED" {
		t.Fatal(string(raw))
	}
	roc := r.Books[2]
	if roc.Committed != books.Ticket || roc.Reserved != books.Ticket || roc.Paper.Qty != 0 || roc.Paper.Realized >= 0 || roc.Paper.BTCFees == 0 || roc.Paper.Cash != roc.Paper.Initial+roc.Paper.Realized || r.Lifecycle.Rows[2].Stage != books.Paused || r.Lifecycle.Rows[2].Reason != "drift" {
		t.Fatal(string(raw))
	}
	for _, index := range []int{-1, 216, 217, 218, 219, 241} {
		if !bytes.Equal(raw, runCLI(index, false)) {
			t.Fatal("restart drift", index)
		}
	}
	if len(runCLI(-1, true)) != 0 {
		t.Fatal("unexpected stdout")
	}
	actual, err := root.ReadFile("receipt")
	check(t, err)
	if !bytes.Equal(raw, actual) {
		t.Fatal("file output drift")
	}
}

func readManifest(t *testing.T) replayManifest {
	data, err := os.ReadFile(manifestPath)
	check(t, err)
	var m replayManifest
	check(t, json.Unmarshal(data, &m))
	return m
}
func exerciseManifest(t *testing.T, m replayManifest, data []byte, restart int) replayResult {
	raw, err := json.Marshal(m)
	check(t, err)
	_, tape, lanes, err := loadReplay(manifestPath, raw, data)
	check(t, err)
	result, err := runManifest(t.TempDir(), m, tape, lanes, restart)
	check(t, err)
	return result
}
func TestReplayControlsAndGaps(t *testing.T) {
	m := readManifest(t)
	pause, stop := 170, 219
	m.Entries[1].Pause = &pause
	m.Stop = &stop
	for _, restart := range []int{171, 220} {
		r := exerciseManifest(t, m, fixtureTape(), restart)
		if !r.Lifecycle.Stopped || !r.Lifecycle.Rows[1].Manual || r.Books[1].Decisions != 2 || r.Books[2].Committed != books.Ticket || r.Books[2].Reserved != books.Ticket || r.Books[2].Paper.Qty == 0 || r.Books[2].Decisions != 3 {
			t.Fatal(r)
		}
	}
	rows := strings.Split(strings.TrimSpace(string(fixtureTape())), "\n")
	rows = append(rows[:35], rows[36:]...)
	r := exerciseManifest(t, readManifest(t), []byte("["+strings.Join(rows, ",")+"]"), 204)
	if len(r.Gaps) != 1 || r.Gaps[0].Count != 1 || r.Books[1].Decisions != 38 || r.Books[2].Decisions != 0 {
		t.Fatal(r)
	}
}
func TestReplayDaily(t *testing.T) {
	m := readManifest(t)
	m.Cadence = "1d"
	var rows strings.Builder
	for i := 0; i <= 152; i++ {
		p := 50000
		if i == 150 {
			p = 60000
		}
		rows.WriteString(replayRow(start.AddDate(0, 0, i), p))
	}
	r := exerciseManifest(t, m, []byte(rows.String()), 151)
	if r.Books[0].Decisions != 3 || r.Books[0].Virtual.Realized >= 0 || r.Books[1].Decisions != 0 || r.Books[2].Decisions != 0 {
		t.Fatal(r)
	}
}
func TestReplayRejectsInvalidInputs(t *testing.T) {
	raw, err := os.ReadFile(manifestPath)
	check(t, err)
	data := []byte(replayRow(start, 50000))
	for _, change := range []func(*replayManifest){
		func(m *replayManifest) { m.Entries = append(m.Entries, m.Entries[2]) },
		func(m *replayManifest) { m.Entries[1].Digest = pin },
		func(m *replayManifest) { m.Entries[0].Digest = pin },
		func(m *replayManifest) { m.Provenance = "native-local-offline-only" },
		func(m *replayManifest) { m.Entries[2].ID = "different" },
	} {
		m := readManifest(t)
		change(&m)
		b, err := json.Marshal(m)
		check(t, err)
		if _, _, _, err = loadReplay(manifestPath, b, data); err == nil {
			t.Fatal("accepted invalid manifest")
		}
	}
	if _, _, _, err = loadReplay(manifestPath, append([]byte(`{"symbol":null,`), raw[1:]...), data); err == nil {
		t.Fatal("duplicate key")
	}
	_, tape, lanes, err := loadReplay(manifestPath, raw, data)
	check(t, err)
	l := lanes[0]
	check(t, l.provision(t.TempDir(), 0, tape))
	check(t, os.Remove(filepath.Join(l.journal.Dir, "paper.paper-runner.lock.lock")))
	if err = l.reopen(); err == nil || !strings.Contains(err.Error(), "lock") {
		t.Fatal("missing lock accepted")
	}
}
func TestExactReplayAmounts(t *testing.T) {
	buy, sale, usd, err := replayAmounts(big.NewRat(5000001, 100), 200000)
	check(t, err)
	if buy != 199999 || sale != 200000 || usd != 10000002 {
		t.Fatal(buy, sale, usd)
	}
	if _, err = shadow.ParseReplayTape([]byte(strings.Repeat(replayRow(start, 50000), 2)), time.Hour); err == nil {
		t.Fatal("duplicate time")
	}
}

func TestReplayCompetingReservations(t *testing.T) {
	m := readManifest(t)
	template, err := os.ReadFile("../../research/intake/roc.json")
	check(t, err)
	m.Entries = nil
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	check(t, err)
	for i := range 5 {
		id := fmt.Sprintf("btc.competitor%d", i)
		raw := bytes.ReplaceAll(template, []byte("btc.research.roc"), []byte(id))
		check(t, root.WriteFile(id, raw, 0600))
		r := new(rules.Registry).Compile(raw)
		m.Entries = append(m.Entries, manifestEntry{ID: id, Digest: r.Digest, Packet: id})
	}
	check(t, root.Close())
	raw, err := json.Marshal(m)
	check(t, err)
	_, tape, lanes, err := loadReplay(filepath.Join(dir, "manifest"), raw, fixtureTape())
	check(t, err)
	r, err := runManifest(t.TempDir(), m, tape, lanes, 219)
	check(t, err)
	if available(lanes) != books.Ticket || r.Books[4].Reserved != 0 || r.Books[4].Committed != 0 || r.Lifecycle.Rows[4].Stage != books.Shadow {
		t.Fatal(r.Books)
	}
}

func TestReplayScientificNotation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bars.jsonl")
	const row = `{"end":"2026-01-01T00:00:00Z","known_at":"2026-01-01T00:00:00Z","o":50000,"h":50001,"l":49999,"c":50000,"v":1e-7}`
	for _, volume := range []string{"0.0000001", "1e-7"} {
		check(t, os.WriteFile(path, []byte(strings.Replace(row, "1e-7", volume, 1)), 0600))
		var out, log bytes.Buffer
		check(t, manifestCLI([]string{"--manifest", manifestPath, "--tape", path}, &out, &log))
	}
}
