//go:build linux

package shadowfleet

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gelt/internal/money"
)

const (
	testFloor      = "0.000207247"
	lockFields     = `"tier3_locked":true,"route":"ROUTE_SHADOW_ONLY"`
	bookFields     = lockFields + `,"as_of":"2025-02-08T00:00:00Z","crypto_tape_sha256":"a","etf_tape_sha256":"b"`
	forwardClock   = `{` + bookFields + `,"bars_processed":3,"crypto_first_date":"2025-02-05T00:00:00Z"}`
	lifecycleClock = `{` + bookFields + `}` + "\n"
	optionsClock   = `{` + lockFields + `,"sessions":[{"at":"2025-02-06T00:00:00Z"},{"at":"2025-02-07T00:00:00Z"}]}` + "\n"
)

// Only the common clock projection is under test here. The CLI suite
// independently drives the full producer schemas.
func TestJournalSetPreflight(t *testing.T) {
	dir := t.TempDir()
	data := [4]string{forwardClock, forwardClock, lifecycleClock, optionsClock}
	var files [4]os.FileInfo
	var total int64
	for i, path := range JournalPaths() {
		name := filepath.Join(dir, filepath.Base(path))
		if err := os.WriteFile(name, []byte(data[i]), 0600); err != nil {
			t.Fatal(err)
		}
		info, err := os.Lstat(name)
		if err != nil {
			t.Fatal(err)
		}
		files[i] = info
		total += info.Size()
	}
	reads := 0
	load := func(path string, size int64) ([]byte, error) {
		i := reads
		reads++
		if path != JournalPaths()[i] || size != int64(len(data[i])) {
			t.Fatalf("unexpected read %q (%d)", path, size)
		}
		return []byte(data[i]), nil
	}
	for _, tc := range []struct {
		quota int64
		floor string
	}{
		{0, testFloor}, {-1, testFloor}, {total - 1, testFloor},
		{total, "0.00020724699999999999999"}, {total, "0.00020724700000000000001"}, {total, "invalid"},
	} {
		got, err := VerifyJournalSet(files, tc.quota, tc.floor, load)
		if err == nil || got != (JournalSummary{}) || reads != 0 {
			t.Fatalf("read before preflight %+v", tc)
		}
	}
	got, err := VerifyJournalSet(files, total, testFloor, load)
	if err != nil || !got.Valid || !got.Tier3Locked || got.OwnerBTCFloor != money.MustParse(testFloor) ||
		got.BytesUsed != total || got.MaxBytes != total || reads != 4 || got.PermissionsChecked != 4 || got.TailsChecked != 4 {
		t.Fatal(got, err)
	}
	for _, i := range []int{1, 2} {
		reads = 0
		old := data[i]
		data[i] = strings.Replace(old, `"a"`, `"c"`, 1)
		if got, err := VerifyJournalSet(files, total, testFloor, load); err == nil || got != (JournalSummary{}) {
			t.Fatal("mixed publication", i)
		}
		data[i] = old
	}
	short := func(string, int64) ([]byte, error) { return nil, nil }
	if got, err := VerifyJournalSet(files, total, testFloor, short); err == nil || got != (JournalSummary{}) {
		t.Fatal("short read")
	}
}

func TestJournalClocksAndTails(t *testing.T) {
	for i, raw := range []string{forwardClock, forwardClock, lifecycleClock, optionsClock} {
		for _, bad := range []string{raw[:len(raw)-1], raw + "\n", raw + "{}", strings.Replace(raw, "true", "false", 1),
			strings.Replace(raw, "ROUTE_SHADOW_ONLY", "ROUTE_PAPER", 1)} {
			if _, err := checkJournalClock(i, []byte(bad)); err == nil {
				t.Fatal("accepted", bad)
			}
		}
	}
	for _, bad := range []string{
		strings.Replace(forwardClock, "02-05", "02-06", 1),
		strings.Replace(forwardClock, "02-08T00", "02-08T01", 1),
		strings.Replace(forwardClock, "02-08", "02-04", 1),
	} {
		if _, err := checkJournalClock(0, []byte(bad)); err == nil {
			t.Fatal(bad)
		}
	}
	for _, day := range []string{"02-06", "02-05"} {
		if _, err := checkJournalClock(3, []byte(strings.Replace(optionsClock, "02-07", day, 1))); err == nil {
			t.Fatal(day)
		}
	}
	cfg := VerifyConfig{Manifest: read(t, manifests+"/btc-ema6-95.json")}
	_, raw := syntheticJournal(t, cfg)
	expectJournalError(t, bytes.NewReader(raw[:len(raw)-1]), cfg, 185, truncated)
}

func TestJournalPathAllowed(t *testing.T) {
	for _, path := range []string{"/", "relative", "/a/../b", "/a//b", "/a/./b", "/a/Sealed-Holdout", "/SEALED-HOLDOUT-x/b",
		"/a/gelt-DATALAKE/b", "/.env/x", "/private/.env.local", "/private/receipt.env.json"} {
		if JournalPathAllowed(path) {
			t.Fatal(path)
		}
	}
	if !JournalPathAllowed("/private/shadow") {
		t.Fatal("clean path refused")
	}
}
